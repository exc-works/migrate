package github

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) { return t(req) }

func TestOpenTreeBySHA(t *testing.T) {
	root, dir, blob := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40)
	responses := map[string]string{
		"commits/release":   fmt.Sprintf(`{"commit":{"tree":{"sha":%q}}}`, root),
		"git/trees/" + root: fmt.Sprintf(`{"tree":[{"path":"db","mode":"040000","sha":%q}]}`, dir),
		"git/trees/" + dir:  fmt.Sprintf(`{"tree":[{"path":"V1__init.sql","mode":"100644","sha":%q}]}`, blob),
		"git/blobs/" + blob: "SELECT 1;",
	}
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" {
			t.Fatal(r.URL.Host)
		}
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/"), "repos/example/demo/")
		s, ok := responses[key]
		if !ok {
			t.Fatal(key)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
	})}
	loc := Location{Owner: "example", Repo: "demo", Directory: "db", Ref: "release"}
	src, err := Open(context.Background(), client, loc)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(src.FS, "V1__init.sql")
	if err != nil || string(got) != "SELECT 1;" {
		t.Fatal(string(got), err)
	}
	loc.MaxTotalBytes = 1
	if _, err := Open(context.Background(), client, loc); err == nil || !strings.Contains(err.Error(), "1 total bytes") {
		t.Fatal(err)
	}
	loc.MaxTotalBytes = 0
	responses["git/trees/"+dir] = `{"truncated":true,"tree":[]}`
	if _, err = Open(context.Background(), client, loc); err == nil {
		t.Fatal("accepted partial tree")
	}
}
