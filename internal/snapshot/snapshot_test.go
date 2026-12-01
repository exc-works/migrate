package snapshot

import (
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
