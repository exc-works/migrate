package snapshot

import (
	"io/fs"
	"strings"
	"testing"
)

func TestRejectInvalidSnapshot(t *testing.T) {
	for _, names := range [][]string{{"../x"}, {"x\\file"}, {"x", "x"}, {"x", "x/file"}, {"x/file", "x"}} {
		b, err := New(0, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			err = b.Add(name, strings.NewReader("x"))
		}
		if err == nil {
			t.Fatal(names)
		}
	}
}

func TestTotalByteLimit(t *testing.T) {
	for _, tc := range []struct{ value, want int64 }{{0, 64 << 20}, {128 << 20, 128 << 20}, {4, 4}} {
		b, err := New(tc.value, 0)
		if err != nil || b.maxTotal != tc.want {
			t.Fatalf("New(%d): %v, %v", tc.value, b, err)
		}
	}
	if _, err := New(-1, 0); err == nil {
		t.Fatal("accepted negative limit")
	}
	b, err := New(4, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		if err := b.Add(name, strings.NewReader("ab")); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Add("third", strings.NewReader("x")); err == nil || !strings.Contains(err.Error(), "4 total bytes") {
		t.Fatal(err)
	}
}

func TestExplicitDirectoryEntries(t *testing.T) {
	b, err := New(0, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Add("lib/script.js", strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	if err := b.AddDir("lib"); err != nil {
		t.Fatal(err)
	}
	if err := b.AddDir("empty"); err != nil {
		t.Fatal(err)
	}
	if err := b.AddDir("lib"); err == nil {
		t.Fatal("accepted duplicate directory")
	}
	if err := b.AddDir("lib/script.js"); err == nil {
		t.Fatal("accepted a file as a directory")
	}
	if err := b.Add("empty", strings.NewReader("")); err == nil {
		t.Fatal("accepted a directory as a file")
	}
	src, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := fs.ReadDir(src.FS, "empty"); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
