//go:build unix

package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestCLICommandHookEnvInheritanceMetadataAndStdoutIsolation(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "cmd.db")
	envDump := filepath.Join(dir, "env_dump.txt")

	t.Setenv("CUSTOM_OPERATOR_VAR", "operator-value-42")
	t.Setenv("MIGRATE_HOOK", "should-be-overridden")

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__init.sql"), `-- +migrate Up
CREATE TABLE items (id INTEGER PRIMARY KEY);
-- +migrate Down
DROP TABLE items;
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "scripts", "record.sh"), `#!/bin/sh
echo "hook stdout line"
echo "hook stderr line" >&2
printf "CUSTOM=%s\nHOOK=%s\nDIR=%s\nDIALECT=%s\nPLANNED=%s\nAPPLIED=%s\nCWD=%s\n" \
  "$CUSTOM_OPERATOR_VAR" "$MIGRATE_HOOK" "$MIGRATE_DIRECTION" "$MIGRATE_DIALECT" \
  "$MIGRATE_PLANNED_COUNT" "$MIGRATE_APPLIED_COUNT" "$(pwd)" > "`+envDump+`"
`, 0o755)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
data_source_name: `+dbPath+`
migration_source: migrations
schema_name: migration_schema
hooks:
  after_up:
    - name: record-env
      command: ["./scripts/record.sh"]
      timeout: 5s
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create"); err != nil {
		t.Fatalf("create: %v", err)
	}
	stdout, stderr, err := runCLICommand(context.Background(), "-w", dir, "up")
	if err != nil {
		t.Fatalf("up failed: %v (stderr=%s)", err, stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("command hook polluted CLI stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "hook stdout line") || !strings.Contains(stderr, "hook stderr line") {
		t.Fatalf("expected command hook output routed to stderr logger, got: %q", stderr)
	}

	raw, err := os.ReadFile(envDump)
	if err != nil {
		t.Fatalf("read env dump: %v", err)
	}
	content := string(raw)
	for _, want := range []string{
		"CUSTOM=operator-value-42",
		"HOOK=afterUp",
		"DIR=up",
		"DIALECT=sqlite",
		"PLANNED=1",
		"APPLIED=1",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("env dump missing %q; got %q", want, content)
		}
	}
}

func TestCLICommandHookTimeoutKillsSpawnedDescendantHoldingPipes(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "timeout.db")
	marker := filepath.Join(dir, "error_hook_ran.txt")

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__init.sql"), `-- +migrate Up
CREATE TABLE rolled_back (id INTEGER);
-- +migrate Down
DROP TABLE rolled_back;
`, 0o644)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
data_source_name: `+dbPath+`
migration_source: migrations
schema_name: migration_schema
error_hook_timeout: 5s
hooks:
  after_each_up:
    - name: hanging-with-child
      command: ["sh", "-c", "sleep 30 & wait"]
      timeout: 200ms
  after_up_error:
    - name: error-marker
      command: ["sh", "-c", "printf '%s:%s' \"$MIGRATE_HOOK\" \"$MIGRATE_VERSION\" > `+marker+`"]
      timeout: 3s
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create"); err != nil {
		t.Fatalf("create: %v", err)
	}

	start := time.Now()
	_, _, err := runCLICommand(context.Background(), "-w", dir, "up")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected up to fail on hanging command hook timeout")
	}
	if elapsed > 6*time.Second {
		t.Fatalf("command hook with lingering child did not terminate within bounded timeout + WaitDelay: elapsed=%v", elapsed)
	}

	// Verify V1 step rolled back because after_each_up timed out before Commit.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	var tblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='rolled_back'").Scan(&tblCount); err != nil {
		t.Fatalf("check rolled_back: %v", err)
	}
	if tblCount != 0 {
		t.Fatalf("expected rolled_back table reverted after hook timeout, got %d", tblCount)
	}

	// Verify after_up_error still ran promptly after timeout cleanup.
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("expected after_up_error marker written: %v", err)
	}
	if string(data) != "afterUpError:1" {
		t.Fatalf("unexpected error hook marker: %q", string(data))
	}
}

func TestCLIMultiDatabaseHooksConcurrentPerTarget(t *testing.T) {
	dir := t.TempDir()
	dbA := filepath.Join(dir, "shard_a.db")
	dbB := filepath.Join(dir, "shard_b.db")
	outDir := filepath.Join(dir, "hook_out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__init.sql"), `-- +migrate Up
CREATE TABLE records (id INTEGER PRIMARY KEY, shard TEXT);
-- +migrate Down
DROP TABLE records;
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "hooks", "seed_shard.ts"), `
export function run(db, event) {
	db.exec("INSERT INTO records (id, shard) VALUES (1, ?)", [event.dataSource]);
}
`, 0o644)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
migration_source: migrations
schema_name: migration_schema
hooks:
  after_each_up:
    - name: tag-shard
      script: hooks/seed_shard.ts
  after_up:
    - name: record-target
      command: ["sh", "-c", "printf '%s' \"$MIGRATE_DATA_SOURCE\" > \"`+outDir+`/$MIGRATE_DATA_SOURCE.txt\""]
      timeout: 5s
data_sources:
  shard_a:
    data_source_name: `+dbA+`
  shard_b:
    data_source_name: `+dbB+`
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create", "--parallel", "2"); err != nil {
		t.Fatalf("multi create: %v", err)
	}
	if _, _, err := runCLICommand(context.Background(), "-w", dir, "up", "--parallel", "2"); err != nil {
		t.Fatalf("multi up: %v", err)
	}

	for name, path := range map[string]string{"shard_a": dbA, "shard_b": dbB} {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		var shard string
		err = db.QueryRow("SELECT shard FROM records WHERE id = 1").Scan(&shard)
		_ = db.Close()
		if err != nil || shard != name {
			t.Fatalf("expected shard %q recorded in %s, got %q err=%v", name, name, shard, err)
		}
		raw, err := os.ReadFile(filepath.Join(outDir, name+".txt"))
		if err != nil || string(raw) != name {
			t.Fatalf("expected command hook file for %s, got %q err=%v", name, string(raw), err)
		}
	}
}

func TestCLICommandHookRedactsInheritedCredentialInLogs(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "redact.db")
	privateDir := filepath.Join(dir, "private hook directory")
	t.Setenv("MY_BACKUP_API_TOKEN", "opaque-val-88421")
	t.Setenv("MIGRATE_TEST_HOOK_DIRECTORY", privateDir)

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__init.sql"), `-- +migrate Up
CREATE TABLE items (id INTEGER);
-- +migrate Down
DROP TABLE items;
`, 0o644)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
data_source_name: `+dbPath+`
migration_source: migrations
schema_name: migration_schema
hooks:
  after_up:
    - name: "${MIGRATE_TEST_HOOK_DIRECTORY}/backup"
      command: ["sh", "-c", "echo \"ok $MY_BACKUP_API_TOKEN\" && echo \"postgres://u:myval77@host/db\" >&2"]
    - name: "${MY_BACKUP_API_TOKEN}"
      command: ["sh", "-c", "echo label-stdout && echo label-stderr >&2"]
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create"); err != nil {
		t.Fatalf("create: %v", err)
	}
	stdout, stderr, err := runCLICommand(context.Background(), "-w", dir, "up")
	if err != nil {
		t.Fatalf("up failed: %v", err)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("expected empty stdout, got %q", stdout)
	}
	if strings.Contains(stderr, "opaque-val-88421") || strings.Contains(stderr, "myval77") || strings.Contains(stderr, privateDir) {
		t.Fatal("command hook leaked a credential or local path into stderr logs")
	}
	for _, want := range []string{`[hook="afterUp:[redacted]"]`, `[hook="afterUp:[REDACTED]"] label-stdout`, `[hook="afterUp:[REDACTED]"] label-stderr`} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("expected sanitized log output %q", want)
		}
	}
}
