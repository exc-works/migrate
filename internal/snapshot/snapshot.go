// Package snapshot assembles a bounded, read-only in-memory migration directory.
package snapshot

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/exc-works/migrate/internal/source"
)

const (
	DefaultMaxEntries = 10000
	MaxFile           = 16 << 20
	defaultMaxTotal   = 64 << 20
)

func ValidPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00") && len(name) <= 4096
}

type entryKind uint8

const (
	implicitDirectory entryKind = iota
	explicitDirectory
	regularFile
)

type Builder struct {
	data       bytes.Buffer
	archive    *zip.Writer
	files      map[string]entryKind
	total      int64
	maxTotal   int64
	maxEntries int64
}

func New(maxTotal, maxEntries int64) (*Builder, error) {
	if maxTotal < 0 {
		return nil, errors.New("MaxTotalBytes must be non-negative")
	}
	if maxTotal == 0 {
		maxTotal = defaultMaxTotal
	}
	if maxEntries < 0 {
		return nil, errors.New("MaxEntries must be non-negative")
	}
	if maxEntries == 0 {
		maxEntries = DefaultMaxEntries
	}
	b := &Builder{
		maxEntries: maxEntries,
		files:      make(map[string]entryKind),
		maxTotal:   maxTotal,
	}
	b.archive = zip.NewWriter(&b.data)
	return b, nil
}

func (b *Builder) MaxEntries() int64 { return b.maxEntries }

func (b *Builder) EntryLimitError() error {
	return fmt.Errorf("migration source exceeds %d entries; increase MaxEntries (CLI: migration_source_max_entries or MIGRATE_SOURCE_MAX_ENTRIES)", b.maxEntries)
}

func (b *Builder) register(name string, kind entryKind) error {
	if !ValidPath(name) {
		return errors.New("invalid snapshot path")
	}
	if prev, exists := b.files[name]; exists && !(prev == implicitDirectory && kind == explicitDirectory) {
		return errors.New("duplicate or conflicting snapshot path")
	}
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if parent, exists := b.files[dir]; exists {
			if parent != regularFile {
				break
			}
			return errors.New("file used as snapshot directory")
		}
		b.files[dir] = implicitDirectory
	}
	b.files[name] = kind
	if int64(len(b.files)) > b.maxEntries {
		return b.EntryLimitError()
	}
	return nil
}

// AddDir preserves an explicit directory entry, including empty directories.
func (b *Builder) AddDir(name string) error {
	if err := b.register(name, explicitDirectory); err != nil {
		return err
	}
	_, err := b.archive.Create(name + "/")
	return err
}

func (b *Builder) Add(name string, r io.Reader) error {
	if err := b.register(name, regularFile); err != nil {
		return err
	}
	f, err := b.archive.CreateHeader(&zip.FileHeader{
		Name:   name,
		Method: zip.Store,
	})
	if err != nil {
		return err
	}
	limit := min(int64(MaxFile), b.maxTotal-b.total)
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if err != nil {
		return errors.New("read snapshot content failed")
	}
	if n > limit {
		if n > b.maxTotal-b.total {
			return fmt.Errorf("migration source exceeds %d total bytes; increase MaxTotalBytes (CLI: migration_source_max_total_bytes or MIGRATE_SOURCE_MAX_TOTAL_BYTES)", b.maxTotal)
		}
		return fmt.Errorf("migration source file exceeds %d bytes", MaxFile)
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
