package github

import (
	"context"
	"encoding/json"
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
	loc := Location{Owner: "example", Repo: "demo", Directory: "db", Ref: "release", Mode: ModeTree}
	src, err := Open(context.Background(), client, loc)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(src.FS, "V1__init.sql")
	if err != nil || string(got) != "SELECT 1;" {
		t.Fatal(string(got), err)
	}
	t.Run("large migration tree", func(t *testing.T) {
		original := responses["git/trees/"+dir]
		defer func() { responses["git/trees/"+dir] = original }()
		const total = 10001
		entries := make([]entry, total)
		for i := range entries {
			entries[i] = entry{Path: fmt.Sprintf("V%d__init.sql", i+1), Mode: modeRegularFile, SHA: blob}
		}
		listing, err := json.Marshal(struct{ Tree []entry }{Tree: entries})
		if err != nil {
			t.Fatal(err)
		}
		responses["git/trees/"+dir] = string(listing)
		if _, err := Open(context.Background(), client, loc); err == nil || !strings.Contains(err.Error(), "10000 entries") {
			t.Fatalf("default entry limit: %v", err)
		}
		large := loc
		large.MaxEntries = total
		src, err := Open(context.Background(), client, large)
		if err != nil {
			t.Fatal(err)
		}
		files, err := src.LoadMigrations()
		if err != nil || len(files) != total {
			t.Fatalf("loaded %d migrations, want %d: %v", len(files), total, err)
		}
	})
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

func TestInvalidLocationRejectsBeforeRequest(t *testing.T) {
	base := Location{Owner: "example", Repo: "demo", Directory: "db/migrations", Ref: "feature/release"}
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid location sent an HTTP request")
		return nil, nil
	})}
	for _, mutate := range []func(*Location){
		func(l *Location) { l.Owner = "org/project" },
		func(l *Location) { l.Repo = ".." },
		func(l *Location) { l.Directory = "../migrations" },
		func(l *Location) { l.Ref = "" },
		func(l *Location) { l.Ref = "." },
		func(l *Location) { l.Mode = "invalid" },
		func(l *Location) { l.MaxArchiveBytes = -1 },
		func(l *Location) { l.MaxEntries = -1 },
		func(l *Location) { l.MaxTotalBytes = -1 },
	} {
		loc := base
		mutate(&loc)
		if _, err := Open(context.Background(), client, loc); err == nil {
			t.Fatalf("accepted invalid location: %+v", loc)
		}
	}
}
