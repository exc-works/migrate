// Package snapshot assembles a bounded, read-only in-memory migration directory.
package snapshot

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/exc-works/migrate/internal/source"
)

const (
	MaxEntries = 10000
	MaxFile    = 16 << 20
	maxTotal   = 64 << 20
)

func ValidPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00") && len(name) <= 4096
}

type Builder struct {
	data    bytes.Buffer
	archive *zip.Writer
	files   map[string]bool // true for regular files, false for ancestor directories
	total   int64
}

func New() *Builder {
	b := &Builder{files: make(map[string]bool)}
	b.archive = zip.NewWriter(&b.data)
	return b
}

func (b *Builder) Add(name string, r io.Reader) error {
	if !ValidPath(name) {
		return errors.New("invalid snapshot path")
	}
	if _, exists := b.files[name]; exists {
		return errors.New("duplicate or conflicting snapshot path")
	}
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if b.files[dir] {
			return errors.New("file used as snapshot directory")
		}
		b.files[dir] = false
	}
	b.files[name] = true
	if len(b.files) > MaxEntries {
		return errors.New("snapshot entry limit exceeded")
	}
	f, err := b.archive.CreateHeader(&zip.FileHeader{
		Name:   name,
		Method: zip.Store,
	})
	if err != nil {
		return err
	}
	limit := min(int64(MaxFile), maxTotal-b.total)
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if err != nil {
		return errors.New("read snapshot content failed")
	}
	if n > limit {
		return errors.New("snapshot byte limit exceeded")
	}
	b.total += n
	return nil
}

func (b *Builder) Finish() (source.FSSource, error) {
	if err := b.archive.Close(); err != nil {
		return source.FSSource{}, err
	}
	r, err := zip.NewReader(bytes.NewReader(b.data.Bytes()), int64(b.data.Len()))
	if err != nil {
		return source.FSSource{}, err
	}
	return source.FSSource{FS: r}, nil
}
