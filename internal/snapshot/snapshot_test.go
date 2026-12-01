package snapshot

import (
	"strings"
	"testing"
)

func TestRejectInvalidSnapshot(t *testing.T) {
	for _, names := range [][]string{{"../x"}, {"x\\file"}, {"x", "x"}, {"x", "x/file"}, {"x/file", "x"}} {
		b := New()
		var err error
		for _, name := range names {
			err = b.Add(name, strings.NewReader("x"))
		}
		if err == nil {
			t.Fatal(names)
		}
	}
}
