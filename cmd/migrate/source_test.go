package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/exc-works/migrate/internal/config"
	"github.com/exc-works/migrate/internal/testssh"
)

func TestRemoteCLIWorkflow(t *testing.T) {
	dir := t.TempDir()
	local := "-- +migrate Up\nCREATE TABLE items(value TEXT);\n-- +migrate Down\nDROP TABLE items;\n"
	files := map[string]string{
		"V1__init.sql":  local,
		"V2__seed.ts":   `import {value} from "./lib/helper"; export function up(db){db.exec("INSERT INTO items VALUES (?)",[value])} export function down(db){db.exec("DELETE FROM items")}`,
		"lib/helper.ts": `export const value="hello"`,
	}
	var lists atomic.Int64
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			http.Error(w, "missing signature", 403)
			return
		}
		if r.URL.Query().Get("list-type") == "2" {
			lists.Add(1)
			switch r.URL.Query().Get("prefix") {
			case "unused/":
				fmt.Fprint(w, "<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>")
				return
			case "markers/":
				fmt.Fprint(w, "<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>markers/</Key></Contents></ListBucketResult>")
				return
			case "release/":
				// Return the populated release below.
			default:
				http.Error(w, "unexpected prefix", 400)
				return
			}
			fmt.Fprint(w, "<ListBucketResult><IsTruncated>false</IsTruncated>")
			for key := range files {
				fmt.Fprintf(w, "<Contents><Key>release/%s</Key><ETag>&quot;revision&quot;</ETag></Contents>", key)
			}
			fmt.Fprint(w, "</ListBucketResult>")
			return
		}
		data, ok := files[strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/"), "example/release/")]
		if !ok || fail.Load() || r.Header.Get("If-Match") != `"revision"` {
			http.Error(w, "unavailable", 412)
			return
		}
		fmt.Fprint(w, data)
	}))
	defer server.Close()
	t.Setenv("AWS_ENDPOINT_URL_S3", server.URL)
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "example")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "example")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	sources := map[string]config.DataSourceConfig{"a": {DataSourceName: filepath.Join(dir, "a.db")}, "b": {DataSourceName: filepath.Join(dir, "b.db")}}
	write := func(name string, c config.FileConfig) {
		t.Helper()
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("single.json", config.FileConfig{Dialect: "sqlite", DataSourceName: sources["a"].DataSourceName})
	write("multi.json", config.FileConfig{Dialect: "sqlite", DataSources: sources, MigrationSource: "s3://example/release/", MigrationSourceMaxTotalBytes: 1})
	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__init.sql"), local, 0600)
	run := func(cfg string, args ...string) {
		t.Helper()
		_, stderr, err := runBatchTestCommand(context.Background(), dir, append([]string{"--config", cfg}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v %s", args, err, stderr)
		}
	}
	// Exercise the file-only setting regardless of the caller's deployment environment.
	for _, name := range []string{"MIGRATE_SOURCE_MAX_TOTAL_BYTES", "MIGRATE_SOURCE_MAX_ENTRIES"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	run("multi.json", "create")
	for _, prefix := range []string{"unused/", "markers/"} {
		write("empty.json", config.FileConfig{Dialect: "sqlite", DataSourceName: sources["a"].DataSourceName, MigrationSource: "s3://example/" + prefix})
		run("empty.json", "up")
		out, _, err := runBatchTestCommand(context.Background(), dir, "--config", "empty.json", "status", "--output", "json")
		if err != nil || strings.TrimSpace(out) != "[]" {
			t.Fatalf("empty source status: %q, %v", out, err)
		}
		run("empty.json", "down", "--all")
	}
	run("single.json", "up")
	if _, _, err := runBatchTestCommand(context.Background(), dir, "--config", "multi.json", "up"); err == nil || !strings.Contains(err.Error(), "1 total bytes") {
		t.Fatalf("file limit: %v", err)
	}
	t.Setenv("MIGRATE_SOURCE_MAX_TOTAL_BYTES", "bogus")
	if _, _, err := runBatchTestCommand(context.Background(), dir, "--config", "multi.json", "up"); err == nil || !strings.Contains(err.Error(), "MIGRATE_SOURCE_MAX_TOTAL_BYTES") {
		t.Fatalf("invalid override: %v", err)
	}
	t.Setenv("MIGRATE_SOURCE_MAX_TOTAL_BYTES", "134217728")
	write("entry-limit.json", config.FileConfig{Dialect: "sqlite", DataSources: sources, MigrationSource: "s3://example/release/", MigrationSourceMaxEntries: 1})
	if _, _, err := runBatchTestCommand(context.Background(), dir, "--config", "entry-limit.json", "status"); err == nil || !strings.Contains(err.Error(), "MIGRATE_SOURCE_MAX_ENTRIES") {
		t.Fatalf("entry limit: %v", err)
	}
	t.Setenv("MIGRATE_SOURCE_MAX_ENTRIES", "50000")
	run("entry-limit.json", "status")
	fail.Store(true)
	if _, _, err := runBatchTestCommand(context.Background(), dir, "--config", "multi.json", "up"); err == nil {
		t.Fatal("accepted failed download")
	}
	fail.Store(false)
	before := lists.Load()
	run("multi.json", "up")
	if lists.Load() != before+1 {
		t.Fatal("expected one source preparation for both targets")
	}
	run("multi.json", "up")
	for _, s := range sources {
		db, err := sql.Open("sqlite", s.DataSourceName)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		err = db.QueryRow("SELECT count(*) FROM items WHERE value='hello'").Scan(&count)
		db.Close()
		if err != nil || count != 1 {
			t.Fatal(count, err)
		}
	}
	run("multi.json", "down", "1")
	if _, _, err := runBatchTestCommand(context.Background(), dir, "--config", "multi.json", "new", "version", "test"); err == nil {
		t.Fatal("generated into remote source")
	}
}

func TestSourceURL(t *testing.T) {
	for _, name := range []string{"s3://user@example/m", "s3://example/m?bad=value", "other://example/m"} {
		if _, err := sourceURL(name); err == nil || strings.Contains(err.Error(), name) {
			t.Fatal("expected sanitized rejection")
		}
	}
	drive := "C:"
	for _, local := range []string{"migrations", drive + `\work\migrations`, drive + "//work/migrations"} {
		if u, err := sourceURL(local); u != nil || err != nil {
			t.Fatal(local)
		}
	}
}

func TestGitHubArchiveSettings(t *testing.T) {
	dir := t.TempDir()
	writeCLIFile(t, filepath.Join(dir, "config.yml"), "dialect: sqlite\ndata_source_name: demo.db\nmigration_source: github://example/demo/db#release\ngithub:\n  max_archive_bytes: -1\n", 0600)
	for _, key := range []string{"MIGRATE_GITHUB_SOURCE_MODE", "MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		_, _, err := runBatchTestCommand(context.Background(), dir, "--config", "config.yml", "status")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %s", err, want)
		}
	}
	check("github.max_archive_bytes")
	t.Setenv("MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES", "bad")
	check("MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES")
	t.Setenv("MIGRATE_GITHUB_SOURCE_MODE", "invalid")
	check("choose tree or zip")
}

func TestGitHubSSHMultiDatabase(t *testing.T) {
	remote := testssh.NewGitRemote(t)
	dir := t.TempDir()
	repo := t.TempDir()
	git := func(args ...string) string { return testssh.Git(t, repo, args...) }
	git("init", "-q", "-b", "main", "--template=")
	git("config", "user.name", "fixture")
	git("config", "user.email", "fixture@example.invalid")
	writeCLIFile(t, filepath.Join(repo, "db", "V1__items.sql"), "-- +migrate Up\nCREATE TABLE items(id INTEGER);\n", 0600)
	git("add", ".")
	git("commit", "-qm", "initial")
	git("push", remote.Repo, "main")
	a, b := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db")
	data := fmt.Sprintf("dialect: sqlite\nmigration_source: github://example/demo/db#main\ngithub:\n  transport: ssh\n  ssh: {host: github-work}\ndata_sources:\n  a: {data_source_name: %q}\n  b: {data_source_name: %q}\n", a, b)
	writeCLIFile(t, filepath.Join(dir, "migration_config.yml"), data, 0600)
	t.Setenv("MIGRATE_GITHUB_SOURCE_MODE", "unused")
	run := func(command string) error { _, _, err := runBatchTestCommand(t.Context(), dir, command); return err }
	if err := run("create"); err != nil {
		t.Fatal(err)
	}
	if err := run("up"); err != nil {
		t.Fatal(err)
	}
	if n := remote.Uploads.Load(); n != 2 {
		t.Fatalf("expected one ref lookup and fetch shared across both targets, got %d sessions", n)
	}
	writeCLIFile(t, filepath.Join(repo, "db", "V2__seed.sql"), "-- +migrate Up\nINSERT INTO items VALUES(1);\n", 0600)
	git("add", ".")
	git("commit", "-qm", "seed")
	git("push", remote.Repo, "main")
	// Switch the file setting back to API and select SSH for this deployment.
	writeCLIFile(t, filepath.Join(dir, "migration_config.yml"), strings.Replace(data, "transport: ssh", "transport: api", 1), 0600)
	t.Setenv("MIGRATE_GITHUB_TRANSPORT", "ssh")
	known, err := os.ReadFile(remote.KnownHosts)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(remote.KnownHosts, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("up"); err == nil || !strings.Contains(err.Error(), "host key") {
		t.Fatalf("expected source preparation failure: %v", err)
	}
	check := func(want int) {
		t.Helper()
		for _, file := range []string{a, b} {
			db, err := sql.Open("sqlite", file)
			if err != nil {
				t.Fatal(err)
			}
			var count int
			err = db.QueryRow("SELECT count(*) FROM items").Scan(&count)
			db.Close()
			if err != nil || count != want {
				t.Fatalf("got %d items, want %d: %v", count, want, err)
			}
		}
	}
	check(0)
	if err := os.WriteFile(remote.KnownHosts, known, 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("up"); err != nil {
		t.Fatal(err)
	}
	check(1)
}
