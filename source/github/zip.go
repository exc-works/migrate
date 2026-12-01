package github

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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

func (r *reader) loadZIP(ctx context.Context, sha, tree string, loc Location, b *snapshot.Builder) (err error) {
	res, err := r.archiveResponse(ctx, sha)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	limit := loc.MaxArchiveBytes
	if limit == 0 {
		limit = defaultMaxArchiveBytes
	}
	limitErr := fmt.Errorf("GitHub ZIP exceeds %d downloaded bytes; increase MaxArchiveBytes (CLI: github_source_max_archive_bytes) or use tree mode", limit)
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
	size, err := io.Copy(f, io.LimitReader(res.Body, limit))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("unable to save GitHub archive")
	}
	if size == limit {
		var probe [1]byte
		if _, err := io.ReadFull(res.Body, probe[:]); err != io.EOF {
			if err == nil {
				return limitErr
			}
			return errors.New("unable to finish GitHub archive download")
		}
	}
	archive, err := zip.NewReader(f, size)
	if err != nil {
		return errors.New("invalid GitHub ZIP archive")
	}
	files, err := indexArchive(ctx, archive, loc.Directory, b)
	if err != nil {
		return err
	}

	// A ZIP may omit export-ignored files and represent submodules as empty
	// directories. The pinned Git tree defines which files constitute a release.
	var listing treeListing
	err = r.metadata(ctx, "git/trees/"+tree+"?recursive=1", &listing)
	if errors.Is(err, errMetadataTooLarge) || (err == nil && listing.Truncated) {
		return r.walk(ctx, tree, "", b, files.add)
	}
	if err != nil {
		return err
	}
	if listing.Tree == nil {
		return errors.New("incomplete GitHub archive tree listing")
	}
	if int64(len(listing.Tree)) > b.MaxEntries() {
		return b.EntryLimitError()
	}
	for _, item := range listing.Tree {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !snapshot.ValidPath(item.Path) || !validSHA(item.SHA) {
			return errors.New("invalid GitHub tree entry")
		}
		switch item.Mode {
		case modeDirectory:
		case modeRegularFile, modeExecutableFile:
			if err := files.add(ctx, item.Path, item.SHA, b); err != nil {
				return err
			}
		default:
			return errors.New("unsupported GitHub migration entry type")
		}
	}
	return nil
}

type archiveFiles map[string]*zip.File

func indexArchive(ctx context.Context, z *zip.Reader, dir string, b *snapshot.Builder) (archiveFiles, error) {
	files := make(archiveFiles)
	root := ""
	prefix := dir + "/"
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		wrapper, relative, ok := strings.Cut(f.Name, "/")
		if !ok || !snapshot.ValidPath(wrapper) || root != "" && root != wrapper {
			return nil, errors.New("invalid GitHub archive root")
		}
		root = wrapper
		name, ok := strings.CutPrefix(relative, prefix)
		if !ok || name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if !snapshot.ValidPath(name) || !f.Mode().IsRegular() || files[name] != nil {
			return nil, errors.New("invalid GitHub archive file")
		}
		if int64(len(files)) >= b.MaxEntries() {
			return nil, b.EntryLimitError()
		}
		files[name] = f
	}
	return files, nil
}

func (files archiveFiles) add(ctx context.Context, name, sha string, b *snapshot.Builder) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f := files[name]
	if f == nil {
		return errors.New("GitHub archive omits a selected Git file; use tree mode")
	}
	body, err := f.Open()
	if err != nil {
		return errors.New("unable to read GitHub archive entry")
	}
	defer body.Close()
	// Match the Git blob object ID even when export-subst or LFS changes the
	// contents of an archive compared with the tree used by the migration runner.
	digest := sha1.New()
	fmt.Fprintf(digest, "blob %d\x00", f.UncompressedSize64)
	if err := b.Add(name, io.TeeReader(body, digest)); err != nil {
		return err
	}
	if hex.EncodeToString(digest.Sum(nil)) != sha {
		return errors.New("GitHub archive content differs from the selected commit; use tree mode")
	}
	return nil
}
