package github

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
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
	root, dir, commit := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40)
	const data = "SELECT 1;"
	const name = "V1__init.sql"
	hash := fmt.Sprintf("%x", sha1.Sum([]byte("blob 9\x00"+data)))
	entries := []entry{{Path: name, Mode: modeRegularFile, SHA: hash}, {Path: "lib", Mode: modeDirectory, SHA: root}, {Path: "lib/helper.js", Mode: modeExecutableFile, SHA: hash}}
	archive := zipFixture(t, map[string]string{"db/" + name: data, "db/lib/helper.js": data, "db-other/file": "unrelated"})
	jsonBody := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, tc := range []struct {
		name      string
		mode      string
		redirect  string
		truncated bool
		limit     int64
		total     int64
		archive   string
		entries   []entry
		wantErr   string
	}{
		{name: "default downloads one archive for all files", redirect: "https://codeload.github.com/example/demo/legacy.zip?token=fixture", limit: int64(len(archive)), total: 2 * int64(len(data))},
		{name: "truncated recursive listing", mode: ModeZIP, truncated: true},
		{name: "archive byte limit", limit: int64(len(archive) - 1), wantErr: "downloaded bytes"},
		{name: "selected byte limit", total: 1, wantErr: "total bytes"},
		{name: "invalid zip", archive: "invalid", wantErr: "invalid GitHub ZIP"},
		{name: "outside redirect", redirect: "https://example.org/archive?token=fixture", wantErr: "invalid GitHub archive redirect"},
		{name: "missing file", entries: []entry{{Path: "ignored.sql", Mode: modeRegularFile, SHA: hash}}, wantErr: "omits"},
		{name: "export substitution", entries: []entry{{Path: name, Mode: modeRegularFile, SHA: root}}, wantErr: "differs"},
		{name: "submodule", entries: []entry{{Path: "module", Mode: "160000", SHA: root}}, wantErr: "unsupported"},
		{name: "traversal", archive: zipFixture(t, map[string]string{"db/../outside": data}), wantErr: "invalid GitHub archive file"},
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
			listing := entries
			if tc.entries != nil {
				listing = tc.entries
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
					body = fmt.Sprintf("{\"sha\":%q,\"commit\":{\"tree\":{\"sha\":%q}}}", commit, root)
				case "git/trees/" + root:
					body = jsonBody(treeListing{Tree: []entry{{Path: "db", Mode: modeDirectory, SHA: dir}}})
				case "git/trees/" + dir + "?recursive=1":
					body = jsonBody(treeListing{Tree: listing, Truncated: tc.truncated})
				case "git/trees/" + dir:
					if !tc.truncated {
						t.Fatal("unexpected non-recursive request")
					}
					body = jsonBody(treeListing{Tree: entries[:1]})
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
			loc := Location{Owner: "example", Repo: "demo", Directory: "db", Ref: "release", Mode: tc.mode, MaxArchiveBytes: tc.limit, MaxTotalBytes: tc.total}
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
			got, err := fs.ReadFile(src.FS, name)
			if err != nil || string(got) != data {
				t.Fatal(string(got), err)
			}
			if tc.redirect != "" {
				if apiCalls != 4 || downloads != 1 {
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
