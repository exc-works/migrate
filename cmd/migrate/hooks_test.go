package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exc-works/migrate/internal/config"
	"github.com/exc-works/migrate/internal/migrate"
	"github.com/exc-works/migrate/internal/script"
	_ "modernc.org/sqlite"
)

func writeCLIFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func runCLICommand(ctx context.Context, args ...string) (string, string, error) {
	var stdout, stderr bytes.Buffer
	cmd := newRootCommand(&stdout, &stderr)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(ctx)
	return stdout.String(), stderr.String(), err
}

func TestBuildCLIHookPanicsWhenNoKindIsSet(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("buildCLIHook did not panic for a hook without an execution kind")
		}
	}()
	buildCLIHook(migrate.HookBeforeUp, config.HookConfig{}, "", script.Options{}, nil, nil)
}

func TestCLIHooksSQLScriptAndDryRun(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.db")

	// Pre-create audit table so hooks can record across transactions.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`
		CREATE TABLE hook_audit (phase TEXT, detail TEXT);
		CREATE TABLE script_runs (seq INTEGER, version TEXT, phase TEXT);
	`); err != nil {
		t.Fatalf("init tables: %v", err)
	}

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__create_items.sql"), `-- +migrate Up
CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);
-- +migrate Down
DROP TABLE items;
`, 0o644)
	writeCLIFile(t, filepath.Join(dir, "migrations", "V2__seed_items.sql"), `-- +migrate Up
INSERT INTO items (id, name) VALUES (1, 'one');
-- +migrate Down
DELETE FROM items WHERE id = 1;
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "hooks", "before_up.sql"), `-- standalone SQL hook without Up/Down directives
INSERT INTO hook_audit (phase, detail) VALUES ('beforeUp', 'sql-ok');
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "hooks", "after_each_up.ts"), `
let runs = 0;
export function run(db, event) {
	runs += 1;
	db.exec(
		"INSERT INTO script_runs (seq, version, phase) VALUES (?, ?, ?)",
		[runs, event.version, event.phase]
	);
}
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "hooks", "after_up.sql"), `
-- +migrate StatementBegin
INSERT INTO hook_audit (phase, detail) VALUES ('afterUp', 'done');
-- +migrate StatementEnd
`, 0o644)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
data_source_name: `+dbPath+`
migration_source: migrations
schema_name: migration_schema
hooks:
  before_up:
    - name: audit-start
      sql: hooks/before_up.sql
  after_each_up:
    - name: track-step
      script: hooks/after_each_up.ts
  after_up:
    - name: audit-end
      sql: hooks/after_up.sql
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create"); err != nil {
		t.Fatalf("cli create: %v", err)
	}

	// Dry-run must print ordered hook summaries and execute zero hooks or migrations.
	dryOut, _, err := runCLICommand(context.Background(), "-w", dir, "up", "--dry-run")
	if err != nil {
		t.Fatalf("cli up --dry-run: %v", err)
	}
	for _, want := range []string{
		"-- hook beforeUp: audit-start (sql: hooks/before_up.sql) (not executed)",
		"CREATE TABLE items",
		"-- hook afterEachUp: track-step (script: hooks/after_each_up.ts) (not executed)",
		"-- hook afterUp: audit-end (sql: hooks/after_up.sql) (not executed)",
	} {
		if !strings.Contains(dryOut, want) {
			t.Fatalf("dry-run output missing %q: %s", want, dryOut)
		}
	}
	if strings.Contains(dryOut, dir) {
		t.Fatalf("dry-run output leaked absolute local path: %s", dryOut)
	}

	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM hook_audit").Scan(&auditCount); err != nil {
		t.Fatalf("query audit after dry-run: %v", err)
	}
	if auditCount != 0 {
		t.Fatalf("dry-run executed hooks; auditCount=%d", auditCount)
	}

	// Real up must run SQL + fresh-VM script hooks in order.
	if _, _, err := runCLICommand(context.Background(), "-w", dir, "up"); err != nil {
		t.Fatalf("cli up: %v", err)
	}

	if err := db.QueryRow("SELECT count(*) FROM hook_audit").Scan(&auditCount); err != nil {
		t.Fatalf("query audit after up: %v", err)
	}
	if auditCount != 2 {
		t.Fatalf("expected 2 audit rows, got %d", auditCount)
	}

	rows, err := db.Query("SELECT seq, version, phase FROM script_runs ORDER BY version ASC")
	if err != nil {
		t.Fatalf("query script_runs: %v", err)
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var seq int
		var ver, phase string
		if err := rows.Scan(&seq, &ver, &phase); err != nil {
			t.Fatalf("scan script_runs: %v", err)
		}
		if seq != 1 || phase != "afterEachUp" {
			t.Fatalf("expected fresh VM seq=1 phase=afterEachUp, got seq=%d phase=%q", seq, phase)
		}
		versions = append(versions, ver)
	}
	if strings.Join(versions, ",") != "1,2" {
		t.Fatalf("expected script hook versions 1,2, got %v", versions)
	}
}

func TestCLIHooksErrorFlowRunsSQLAndScriptErrorHooks(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "err.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE err_log (phase TEXT, version TEXT, err_msg TEXT);"); err != nil {
		t.Fatalf("create err_log: %v", err)
	}

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__broken.sql"), `-- +migrate Up
CREATE TABLE ok_first (id INTEGER);
INSERT INTO nonexistent_table (id) VALUES (1);
-- +migrate Down
DROP TABLE ok_first;
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "hooks", "step_err.ts"), `
export function run(db, event) {
	db.exec(
		"INSERT INTO err_log (phase, version, err_msg) VALUES (?, ?, ?)",
		[event.phase, event.version, event.error]
	);
}
`, 0o644)

	writeCLIFile(t, filepath.Join(dir, "hooks", "run_err.sql"), `
INSERT INTO err_log (phase, version, err_msg) VALUES ('afterUpError', '1', 'recorded');
`, 0o644)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
data_source_name: `+dbPath+`
migration_source: migrations
schema_name: migration_schema
error_hook_timeout: 10s
hooks:
  after_each_up_error:
    - name: log-step-err
      script: hooks/step_err.ts
  after_up_error:
    - name: log-run-err
      sql: hooks/run_err.sql
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, _, err := runCLICommand(context.Background(), "-w", dir, "up"); err == nil {
		t.Fatal("expected up to fail on broken migration")
	}

	var count int
	if err := db.QueryRow("SELECT count(*) FROM err_log").Scan(&count); err != nil {
		t.Fatalf("query err_log: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 error hook log rows, got %d", count)
	}

	var stepErrMsg string
	if err := db.QueryRow("SELECT err_msg FROM err_log WHERE phase = 'afterEachUpError'").Scan(&stepErrMsg); err != nil {
		t.Fatalf("query step err_msg: %v", err)
	}
	if !strings.Contains(stepErrMsg, "V1__broken.sql") {
		t.Fatalf("expected sanitized filename summary in event.error, got %q", stepErrMsg)
	}
}

func TestHookLogWriterRedactsSensitiveOutput(t *testing.T) {
	var lines []string
	redactor := newHookOutputRedactor([]string{"example-dsn-value-991", "inherited-credential-xyz"})
	writer := &hookLogWriter{
		redactor: redactor,
		logFn: func(line string) {
			lines = append(lines, line)
		},
	}

	pemHeader := "-----BEGIN " + "PRIVATE KEY-----"
	pemFooter := "-----END " + "PRIVATE KEY-----"
	const syntheticPayload = "synthetic test payload, deliberately invalid as PEM data"
	input := strings.Join([]string{
		"normal status line",
		"connecting with example-dsn-value-991",
		"raw value inherited-credential-xyz",
		"url postgres://alice:topval123@db.example:5432/app",
		"kv " + "pass" + "word=\"quoted val\" and " + "tok" + "en=abc987",
		"Authorization: Bearer bearerVal999",
		pemHeader,
		syntheticPayload,
		pemFooter,
		"after key line",
	}, "\n") + "\n"

	if _, err := writer.Write([]byte(input)); err != nil {
		t.Fatalf("write: %v", err)
	}
	writer.Flush()

	joined := strings.Join(lines, "\n")
	for _, leaked := range []string{
		"example-dsn-value-991",
		"inherited-credential-xyz",
		"topval123",
		"quoted val",
		"abc987",
		"bearerVal999",
		syntheticPayload,
	} {
		if strings.Contains(joined, leaked) {
			t.Fatalf("redactor leaked %q in output: %q", leaked, joined)
		}
	}
	for _, kept := range []string{"normal status line", "[REDACTED]", "[REDACTED PRIVATE KEY]", "after key line"} {
		if !strings.Contains(joined, kept) {
			t.Fatalf("expected %q in sanitized output: %q", kept, joined)
		}
	}
}

func TestHookLogWriterSuppressesOversizedSensitiveOutput(t *testing.T) {
	const credential = "synthetic-opaque-token-123456"
	const payload = "synthetic key-block line"
	var lines []string
	writer := &hookLogWriter{
		redactor: newHookOutputRedactor([]string{credential}),
		logFn: func(line string) {
			lines = append(lines, line)
		},
	}
	for _, chunk := range []string{
		strings.Repeat("x", maxHookLogLineBytes-16) + credential + "\n",
		"safe output before key block\n",
		strings.Repeat("x", maxHookLogLineBytes+1) + "----",
		"-BEGIN " + "PRIVATE KEY-----\n" + payload + "\n",
		"-----END " + "PRIVATE KEY-----\n",
		"safe output after key block",
	} {
		if _, err := writer.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	writer.Flush()
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "synthetic-opaque") || strings.Contains(joined, payload) {
		t.Fatal("oversized output exposed a credential prefix or key-block content")
	}
	for _, want := range []string{"[REDACTED oversized command output]", "safe output before key block", "safe output after key block"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in log output", want)
		}
	}
}

func TestCLIHooksDryRunRedactsAbsoluteHookPaths(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "abs.db")
	sqlPath := filepath.Join(dir, "hooks", "init_hook.sql")
	scriptPath := filepath.Join(dir, "hooks", "check_hook.ts")

	writeCLIFile(t, filepath.Join(dir, "migrations", "V1__init.sql"), `-- +migrate Up
CREATE TABLE items (id INTEGER);
-- +migrate Down
DROP TABLE items;
`, 0o644)
	writeCLIFile(t, sqlPath, "SELECT 1;\n", 0o644)
	writeCLIFile(t, scriptPath, "export function run(db, event) {}\n", 0o644)

	cfgPath := filepath.Join(dir, "migration_config.yml")
	writeCLIFile(t, cfgPath, `dialect: sqlite
data_source_name: `+dbPath+`
migration_source: migrations
schema_name: migration_schema
hooks:
  before_up:
    - name: abs-sql
      sql: `+sqlPath+`
  after_up:
    - name: abs-script
      script: `+scriptPath+`
`, 0o644)

	if _, _, err := runCLICommand(context.Background(), "-w", dir, "create"); err != nil {
		t.Fatalf("create: %v", err)
	}
	dryOut, _, err := runCLICommand(context.Background(), "-w", dir, "up", "--dry-run")
	if err != nil {
		t.Fatalf("up --dry-run: %v", err)
	}
	if strings.Contains(dryOut, dir) {
		t.Fatalf("dry-run leaked absolute hook path: %q", dryOut)
	}
	for _, want := range []string{
		"-- hook beforeUp: abs-sql (sql: init_hook.sql) (not executed)",
		"-- hook afterUp: abs-script (script: check_hook.ts) (not executed)",
	} {
		if !strings.Contains(dryOut, want) {
			t.Fatalf("expected %q in dry-run output: %q", want, dryOut)
		}
	}
}
