package script

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestHookScriptRunsFreshVMPerInvocationWithFrozenEvent(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "script_hook.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE hook_runs (seq INTEGER, phase TEXT, version TEXT, err_text TEXT);"); err != nil {
		t.Fatalf("create table: %v", err)
	}

	// Module-level counter must reset on every instantiation. Hook phases own transactions.
	src := `
let counter = 0;
export const config = {transaction: "ignored for hooks"};
export function run(db, event) {
	counter += 1;
	try {
		event.phase = "mutated";
	} catch (_) {}
	if (event.phase === "mutated") {
		throw new Error("event object was mutable");
	}
	db.exec(
		"INSERT INTO hook_runs (seq, phase, version, err_text) VALUES (?, ?, ?, ?)",
		[counter, event.phase, event.version, event.error]
	);
}
`
	prog, err := CompileHook("verify_step.ts", src, Options{})
	if err != nil {
		t.Fatalf("compile hook: %v", err)
	}
	ctx := context.Background()
	if _, err := prog.Instantiate(ctx); err != nil {
		t.Fatalf("validate exports: %v", err)
	}

	for _, ver := range []string{"1", "2"} {
		ev := HookScriptEvent{
			Phase:      "afterEachUp",
			Direction:  "up",
			Dialect:    "sqlite",
			SchemaName: "migration_schema",
			Version:    ver,
			Filename:   "V" + ver + "__test.sql",
			Error:      "",
		}
		invocation, err := prog.Instantiate(ctx)
		if err != nil {
			t.Fatalf("instantiate hook for v%s: %v", ver, err)
		}
		if err := invocation.ExecuteHook(ctx, db, "sqlite", ev); err != nil {
			t.Fatalf("execute hook for v%s: %v", ver, err)
		}
	}

	rows, err := db.Query("SELECT seq, phase, version FROM hook_runs ORDER BY version ASC")
	if err != nil {
		t.Fatalf("query hook_runs: %v", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var seq int
		var phase, version string
		if err := rows.Scan(&seq, &phase, &version); err != nil {
			t.Fatalf("scan: %v", err)
		}
		count++
		if seq != 1 {
			t.Fatalf("expected isolated fresh VM counter=1 for v%s, got %d", version, seq)
		}
		if phase != "afterEachUp" {
			t.Fatalf("unexpected phase %q", phase)
		}
	}
	if count != 2 {
		t.Fatalf("expected 2 hook_runs rows, got %d", count)
	}
}

func TestHookScriptRejectsAsyncAndMissingRun(t *testing.T) {
	p1, err := CompileHook("missing.js", `export function up(db) {}`, Options{})
	if err != nil {
		t.Fatalf("compile missing.js: %v", err)
	}
	if _, err := p1.Instantiate(context.Background()); err == nil {
		t.Fatal("expected error for missing run export")
	}

	p2, err := CompileHook("async.js", `export async function run(db, event) {}`, Options{})
	if err != nil {
		t.Fatalf("compile async.js: %v", err)
	}
	if _, err := p2.Instantiate(context.Background()); err == nil {
		t.Fatal("expected error for async run export")
	}
}
