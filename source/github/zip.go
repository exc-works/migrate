package github

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/exc-works/migrate/internal/snapshot"
)

const defaultMaxArchiveBytes = 256 << 20

func (r *reader) archiveResponse(ctx context.Context, sha string) (*http.Response, error) {
	res, err := r.request(ctx, "zipball/"+sha, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound {
		return nil, fmt.Errorf("GitHub archive request returned HTTP %d", res.StatusCode)
	}
	target, err := res.Location()
	if err != nil || target.Scheme != "https" || target.Host != "codeload.github.com" || target.User != nil {
		return nil, errors.New("invalid GitHub archive redirect")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errors.New("invalid GitHub archive URL")
	}
	// A caller-supplied transport can inject authentication on every request.
	// A fresh client keeps it and the API client's cookie jar off codeload.
	client := http.Client{
		Timeout:       r.client.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	download, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("GitHub archive download failed")
	}
	if download.StatusCode != http.StatusOK {
		download.Body.Close()
		return nil, fmt.Errorf("GitHub archive download returned HTTP %d", download.StatusCode)
	}
	return download, nil
}

func (r *reader) loadZIP(ctx context.Context, sha string, loc Location, b *snapshot.Builder) (err error) {
	res, err := r.archiveResponse(ctx, sha)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	limit := loc.MaxArchiveBytes
	if limit == 0 {
		limit = defaultMaxArchiveBytes
	}
	limitErr := fmt.Errorf("GitHub ZIP exceeds %d downloaded bytes; increase MaxArchiveBytes (CLI: github.max_archive_bytes) or use tree mode", limit)
	if res.ContentLength > limit {
		return limitErr
	}
	f, err := os.CreateTemp("", "migrate-github-*.zip")
	if err != nil {
		return errors.New("unable to create temporary GitHub archive")
	}
	defer func() {
		closeErr := f.Close()
		removeErr := os.Remove(f.Name())
		if err == nil && (closeErr != nil || removeErr != nil) {
			err = errors.New("unable to clean up temporary GitHub archive")
		}
	}()
	size, err := io.Copy(f, http.MaxBytesReader(nil, res.Body, limit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return limitErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("unable to save GitHub archive")
	}
	archive, err := zip.NewReader(f, size)
	if err != nil {
		return errors.New("invalid GitHub ZIP archive")
	}
	return readArchiveDirectory(ctx, archive, loc.Directory, b)
}

func readArchiveDirectory(ctx context.Context, archive *zip.Reader, dir string, b *snapshot.Builder) error {
	var root string
	found := false
	for _, f := range archive.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		wrapper, relative, ok := strings.Cut(f.Name, "/")
		if !ok || !snapshot.ValidPath(wrapper) || (root != "" && root != wrapper) {
			return errors.New("invalid GitHub archive root")
		}
		root = wrapper
		path := strings.TrimSuffix(relative, "/")
		if path == "" || path == dir || strings.HasPrefix(dir, path+"/") {
			if f.Mode().Type() != fs.ModeDir {
				return errors.New("GitHub archive path is not a directory")
			}
			found = found || path == dir
			continue
		}
		name, selected := strings.CutPrefix(path, dir+"/")
		if !selected {
			continue
		}
		found = true
		switch f.Mode().Type() {
		case fs.ModeDir:
			if err := b.AddDir(name); err != nil {
				return err
			}
		case 0:
			if err := addArchiveFile(f, name, b); err != nil {
				return err
			}
		default:
			return errors.New("unsupported GitHub archive entry type")
		}
	}
	if !found {
		return errors.New("migration directory not found in GitHub archive")
	}
	return nil
}

func addArchiveFile(f *zip.File, name string, b *snapshot.Builder) error {
	body, err := f.Open()
	if err != nil {
		return errors.New("unable to read GitHub archive entry")
	}
	defer body.Close()
	return b.Add(name, body)
}
