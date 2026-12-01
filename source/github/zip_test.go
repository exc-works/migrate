package github

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
)

func zipFixture(t *testing.T, contents map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range contents {
		w, err := z.Create("example-demo-f00/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestOpenZIP(t *testing.T) {
	commit := strings.Repeat("3", 40)
	const data = "SELECT 1;"
	const name = "V1__init.sql"
	archive := zipFixture(t, map[string]string{"db/" + name: data, "db/lib/helper.js": data, "db-other/file": "unrelated"})
	for _, tc := range []struct {
		name       string
		mode       string
		redirect   string
		emptyDir   bool
		limit      int64
		total      int64
		archive    string
		maxEntries int64
		wantErr    string
	}{
		{name: "default downloads one archive for all files", redirect: "https://codeload.github.com/example/demo/legacy.zip?token=fixture", limit: int64(len(archive)), total: 2 * int64(len(data))},
		{name: "explicit ZIP", mode: ModeZIP},
		{name: "empty selected directory", archive: zipFixture(t, map[string]string{"db/": ""}), emptyDir: true},
		{name: "missing directory", archive: zipFixture(t, map[string]string{"db-other/file": data}), wantErr: "directory not found"},
		{name: "explicit directories count", archive: zipFixture(t, map[string]string{"db/one/": "", "db/two/": ""}), maxEntries: 1, wantErr: "1 entries"},
		{name: "archive byte limit", limit: int64(len(archive) - 1), wantErr: "downloaded bytes"},
		{name: "selected byte limit", total: 1, wantErr: "total bytes"},
		{name: "invalid zip", archive: "invalid", wantErr: "invalid GitHub ZIP"},
		{name: "outside redirect", redirect: "https://example.org/archive?token=fixture", wantErr: "invalid GitHub archive redirect"},
		{name: "traversal", archive: zipFixture(t, map[string]string{"db/../outside": data}), wantErr: "invalid snapshot path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
				t.Setenv(key, tmp)
			}
			payload := archive
			if tc.archive != "" {
				payload = tc.archive
			}
			apiCalls, downloads := 0, 0
			response := func(status int, s string) *http.Response {
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(s)), ContentLength: -1, Header: make(http.Header)}
			}
			previous := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = previous })
			http.DefaultTransport = transport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != tc.redirect || req.URL.Host != "codeload.github.com" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Fatal("unexpected archive request or credentials")
				}
				downloads++
				return response(200, payload), nil
			})
			client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "api.github.com" {
					t.Fatal("credential-bearing transport called for another host")
				}
				apiCalls++
				key := strings.TrimPrefix(strings.TrimPrefix(req.URL.RequestURI(), "/"), "repos/example/demo/")
				var body string
				switch key {
				case "commits/release":
					body = fmt.Sprintf(`{"sha":%q}`, commit)
				case "zipball/" + commit:
					if tc.redirect != "" {
						res := response(302, "")
						res.Header.Set("Location", tc.redirect)
						return res, nil
					}
					body = payload
				default:
					t.Fatalf("unexpected API endpoint %s", key)
				}
				return response(200, body), nil
			})}
			loc := Location{Owner: "example", Repo: "demo", Directory: "db", Ref: "release", Mode: tc.mode, MaxArchiveBytes: tc.limit, MaxTotalBytes: tc.total, MaxEntries: tc.maxEntries}
			src, err := Open(context.Background(), client, loc)
			left, readErr := os.ReadDir(tmp)
			if readErr != nil || len(left) != 0 {
				t.Fatal("archive cleanup", left, readErr)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "token=") {
					t.Fatalf("got %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.emptyDir {
				files, err := fs.ReadDir(src.FS, ".")
				if err != nil || len(files) != 0 {
					t.Fatalf("empty directory: %v, %v", files, err)
				}
				return
			}
			got, err := fs.ReadFile(src.FS, name)
			if err != nil || string(got) != data {
				t.Fatal(string(got), err)
			}
			if tc.redirect != "" {
				if apiCalls != 2 || downloads != 1 {
					t.Fatalf("got %d API calls and %d archive downloads", apiCalls, downloads)
				}
				if _, err := fs.Stat(src.FS, "lib/helper.js"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := fs.Stat(src.FS, "db-other/file"); !os.IsNotExist(err) {
				t.Fatalf("unrelated archive file: %v", err)
			}
		})
	}
}
