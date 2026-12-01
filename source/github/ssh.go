package github

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/exc-works/migrate"
	"github.com/exc-works/migrate/internal/snapshot"
)

// SSHOptions selects the Host entry in the runtime account's OpenSSH config.
type SSHOptions struct{ Host string }

var sshHostName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*$")
var gitRepositoryPart = regexp.MustCompile("^[A-Za-z0-9._][A-Za-z0-9._-]*$")

// OpenSSH fetches the selected commit over SSH and materializes its raw blobs.
// Authentication and host trust come from OpenSSH. API download options are ignored.
func OpenSSH(ctx context.Context, loc Location, opts SSHOptions) (src migrate.FSSource, err error) {
	host := cmp.Or(opts.Host, "github.com")
	if !sshHostName.MatchString(host) {
		return src, errors.New("invalid GitHub SSH host alias")
	}
	loc.Mode = ModeTree
	if err := loc.validate(); err != nil {
		return src, err
	}
	if !gitRepositoryPart.MatchString(loc.Owner) || !gitRepositoryPart.MatchString(loc.Repo) {
		return src, errors.New("invalid GitHub SSH repository")
	}
	b, err := snapshot.New(loc.MaxTotalBytes, loc.MaxEntries)
	if err != nil {
		return src, err
	}
	tmp, err := os.MkdirTemp("", "migrate-github-ssh-")
	if err != nil {
		return src, errors.New("unable to create temporary Git repository")
	}
	defer func() {
		if cleanup := os.RemoveAll(tmp); cleanup != nil && err == nil {
			src = migrate.FSSource{}
			err = errors.New("unable to remove temporary Git repository")
		}
	}()
	session, err := newGitSession(tmp)
	if err != nil {
		return src, err
	}
	if err := session.checkHost(ctx, host); err != nil {
		return src, err
	}
	remote := "git@" + host + ":" + loc.Owner + "/" + loc.Repo + ".git"
	commit, err := session.fetch(ctx, remote, loc.Ref)
	if err != nil {
		return src, err
	}
	if err := session.loadDirectory(ctx, commit, loc.Directory, b); err != nil {
		return src, err
	}
	if err := ctx.Err(); err != nil {
		return src, err
	}
	return b.Finish()
}

func (s *gitSession) loadDirectory(ctx context.Context, commit, directory string, b *snapshot.Builder) error {
	// Check each component's tree mode, including a gitlink whose object
	// happens to be available in this repository.
	tree := commit
	for part := range strings.SplitSeq(directory, "/") {
		record, err := s.output(ctx, s.git, "unable to locate GitHub SSH migration directory",
			"--literal-pathspecs", "ls-tree", "-z", tree, "--", part)
		if err != nil {
			return err
		}
		header, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !ok || name != part+"\x00" || len(fields) != 3 || fields[0] != modeDirectory || fields[1] != "tree" || !validSHA(fields[2]) {
			return errors.New("GitHub SSH migration directory not found or not a tree")
		}
		tree = fields[2]
	}
	var blobs []entry
	err := s.run(ctx, s.git, []string{"ls-tree", "-r", "-t", "-z", tree}, nil, func(out io.Reader) error {
		records := bufio.NewReaderSize(out, 8192)
		for count := int64(0); ; count++ {
			raw, err := records.ReadSlice(0)
			if err == io.EOF && len(raw) == 0 {
				return nil
			}
			if err != nil {
				return errors.New("invalid GitHub SSH tree record")
			}
			if count >= b.MaxEntries() {
				return b.EntryLimitError()
			}
			header, path, ok := strings.Cut(string(raw[:len(raw)-1]), "\t")
			fields := strings.Fields(header)
			if !ok || len(fields) != 3 || !snapshot.ValidPath(path) || !validSHA(fields[2]) {
				return errors.New("invalid GitHub SSH tree entry")
			}
			switch fields[0] {
			case modeDirectory:
				if err := b.AddDir(path); err != nil {
					return err
				}
			case modeRegularFile, modeExecutableFile:
				blobs = append(blobs, entry{
					Path: path,
					SHA:  fields[2],
				})
			default:
				return errors.New("unsupported GitHub SSH migration entry type")
			}
		}
	}, "unable to read GitHub SSH migration tree")
	if err != nil || len(blobs) == 0 {
		return err
	}
	var ids strings.Builder
	for _, blob := range blobs {
		ids.WriteString(blob.SHA)
		ids.WriteByte('\n')
	}
	return s.run(ctx, s.git, []string{"cat-file", "--batch"}, strings.NewReader(ids.String()), func(out io.Reader) error {
		r := bufio.NewReader(out)
		for _, blob := range blobs {
			header, err := r.ReadSlice('\n')
			if err != nil {
				return errors.New("incomplete GitHub SSH blob response")
			}
			fields := strings.Fields(string(header))
			if len(fields) != 3 || fields[0] != blob.SHA || fields[1] != "blob" {
				return errors.New("invalid GitHub SSH blob response")
			}
			size, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil || size < 0 {
				return errors.New("invalid GitHub SSH blob size")
			}
			data := &io.LimitedReader{
				R: r,
				N: size,
			}
			if err := b.Add(blob.Path, data); err != nil {
				return err
			}
			end, err := r.ReadByte()
			if data.N != 0 || err != nil || end != '\n' {
				return errors.New("incomplete GitHub SSH blob")
			}
		}
		return nil
	}, "unable to read GitHub SSH migration blobs")
}
