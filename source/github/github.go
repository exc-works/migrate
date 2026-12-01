// Package github loads migration directories using the GitHub.com REST API or Git over SSH.
package github

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/exc-works/migrate"
	"github.com/exc-works/migrate/internal/snapshot"
	"github.com/go-playground/validator/v10"
)

const (
	ModeTree    = "tree"
	ModeZIP     = "zip"
	DefaultMode = ModeZIP
)

var locationValidator = validator.New(validator.WithRequiredStructEnabled())

type Location struct {
	// Mode selects a repository archive (zip, the default) or individual blobs (tree).
	Mode string `validate:"oneof=zip tree"`
	// MaxArchiveBytes caps the downloaded ZIP before extracting the selected directory.
	// Zero uses 256 MiB.
	MaxArchiveBytes int64  `validate:"gte=0"`
	Owner           string `validate:"required,excludes=/"`
	Repo            string `validate:"required,excludes=/"`
	Directory       string
	Ref             string `validate:"required,ne=.,ne=.."`

	// MaxTotalBytes limits the combined size of the files. Zero uses 64 MiB.
	MaxTotalBytes int64
	// MaxEntries limits files and directories in the snapshot. Zero uses 10,000.
	MaxEntries int64
}

func (loc Location) validate() error {
	if loc.Mode == ModeTree {
		loc.MaxArchiveBytes = 0 // The download limit applies only to archives.
	}
	if err := locationValidator.Struct(loc); err != nil {
		field := err.(validator.ValidationErrors)[0].StructField()
		switch field {
		case "Mode":
			return errors.New("unsupported GitHub source mode; choose tree or zip")
		case "MaxArchiveBytes":
			return errors.New("MaxArchiveBytes must be non-negative")
		default:
			return fmt.Errorf("invalid GitHub location field %s", field)
		}
	}
	if !snapshot.ValidPath(loc.Owner) || !snapshot.ValidPath(loc.Repo) || !snapshot.ValidPath(loc.Directory) {
		return errors.New("invalid GitHub migration location")
	}
	return nil
}

// GitHub returns Git tree modes as octal strings. Both regular file modes
// identify blobs. Symlinks (120000) and submodules (160000) are rejected.
// https://docs.github.com/en/rest/git/trees#get-a-tree
const (
	modeDirectory      = "040000"
	modeRegularFile    = "100644"
	modeExecutableFile = "100755"
)

type entry struct {
	Path string
	Mode string
	SHA  string
}

type reader struct {
	client http.Client
	base   string
	budget int64
}

func validSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Open resolves the ref once and loads the selected directory from that commit.
// The supplied client's transport may authenticate requests to api.github.com.
func Open(ctx context.Context, client *http.Client, loc Location) (migrate.FSSource, error) {
	var empty migrate.FSSource
	loc.Mode = cmp.Or(loc.Mode, DefaultMode)
	if client == nil {
		return empty, errors.New("GitHub HTTP client is required")
	}
	if err := loc.validate(); err != nil {
		return empty, err
	}
	b, err := snapshot.New(loc.MaxTotalBytes, loc.MaxEntries)
	if err != nil {
		return empty, err
	}
	r := reader{
		client: *client,
		base:   "https://api.github.com/repos/" + url.PathEscape(loc.Owner) + "/" + url.PathEscape(loc.Repo) + "/",
		budget: b.MaxEntries(),
	}
	r.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var commit struct {
		SHA    string
		Commit struct{ Tree struct{ SHA string } }
	}
	if err := r.metadata(ctx, "commits/"+url.PathEscape(loc.Ref), &commit); err != nil {
		return empty, err
	}
	if loc.Mode == ModeZIP {
		if !validSHA(commit.SHA) {
			return empty, errors.New("invalid GitHub commit SHA")
		}
		err = r.loadZIP(ctx, commit.SHA, loc, b)
	} else {
		err = r.loadTree(ctx, commit.Commit.Tree.SHA, loc.Directory, b)
	}
	if err != nil {
		return empty, err
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	return b.Finish()
}

func (r *reader) loadTree(ctx context.Context, tree, directory string, b *snapshot.Builder) error {
	for _, part := range strings.Split(directory, "/") {
		items, err := r.tree(ctx, tree)
		if err != nil {
			return err
		}
		tree = ""
		for _, item := range items {
			if item.Path == part && item.Mode == modeDirectory {
				tree = item.SHA
				break
			}
		}
		if tree == "" {
			return errors.New("GitHub migration directory not found")
		}
	}

	return r.walk(ctx, tree, "", b)
}

func (r *reader) request(ctx context.Context, endpoint, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid GitHub API request")
	}
	req.Header.Set("Accept", accept)
	res, err := r.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("GitHub migration request failed")
	}
	return res, nil
}

func (r *reader) get(ctx context.Context, endpoint, accept string) (io.ReadCloser, error) {
	res, err := r.request(ctx, endpoint, accept)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("GitHub migration request returned HTTP %d; check repository, ref and read permission", res.StatusCode)
	}
	return res.Body, nil
}

func (r *reader) metadata(ctx context.Context, endpoint string, out any) error {
	body, err := r.get(ctx, endpoint, "application/vnd.github+json")
	if err != nil {
		return err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, snapshot.MaxFile+1))
	if len(data) > snapshot.MaxFile {
		return errors.New("oversized GitHub metadata")
	}
	if err != nil || json.Unmarshal(data, out) != nil {
		return errors.New("invalid GitHub metadata")
	}
	return nil
}

func (r *reader) tree(ctx context.Context, sha string) ([]entry, error) {
	if !validSHA(sha) {
		return nil, errors.New("invalid GitHub tree SHA")
	}
	var t treeListing
	if err := r.metadata(ctx, "git/trees/"+sha, &t); err != nil {
		return nil, err
	}
	if t.Truncated || t.Tree == nil {
		return nil, errors.New("incomplete GitHub tree listing")
	}
	return t.Tree, nil
}

type treeListing struct {
	Tree      []entry
	Truncated bool
}

func (r *reader) addBlob(ctx context.Context, name, sha string, b *snapshot.Builder) error {
	body, err := r.get(ctx, "git/blobs/"+sha, "application/vnd.github.raw+json")
	if err != nil {
		return err
	}
	defer body.Close()
	return b.Add(name, body)
}

func (r *reader) walk(ctx context.Context, sha, prefix string, b *snapshot.Builder) error {
	items, err := r.tree(ctx, sha)
	if err != nil {
		return err
	}
	r.budget -= int64(len(items))
	if r.budget < 0 {
		return b.EntryLimitError()
	}
	for _, item := range items {
		name := prefix + item.Path
		if strings.Contains(item.Path, "/") || !snapshot.ValidPath(name) || !validSHA(item.SHA) {
			return errors.New("invalid GitHub tree entry")
		}
		switch item.Mode {
		case modeDirectory:
			if err := r.walk(ctx, item.SHA, name+"/", b); err != nil {
				return err
			}
		case modeRegularFile, modeExecutableFile:
			if err := r.addBlob(ctx, name, item.SHA, b); err != nil {
				return err
			}
		default:
			return errors.New("unsupported GitHub migration entry type")
		}
	}
	return nil
}
