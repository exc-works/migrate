package migrate

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/exc-works/migrate/internal/dialect"
	"github.com/exc-works/migrate/internal/logger"
	"github.com/exc-works/migrate/internal/parser"
	"github.com/exc-works/migrate/internal/source"
	_ "modernc.org/sqlite"
)

func openHookTestSQLite(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "hooks.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func newSQLiteHookService(t *testing.T, ctx context.Context, db *sql.DB, files []source.Migration, hooks Hooks, dryRun bool, dryOut *bytes.Buffer) *Service {
	t.Helper()
	cfg := Config{
		Dialect:         dialect.SQLiteDialect{},
		DB:              db,
		Logger:          logger.NoopLogger{},
		SchemaName:      "migration_schema",
		DataSourceName:  "shard_0",
		MigrationSource: source.StringSource{Migrations: files},
		DryRun:          dryRun,
		Hooks:           hooks,
	}
	if dryOut != nil {
		cfg.DryRunOutput = dryOut
	}
	svc, err := NewService(ctx, cfg)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc
}

func TestNewServiceValidatesHooksAndTimeout(t *testing.T) {
	db := openHookTestSQLite(t)
	base := Config{
		Dialect:         dialect.SQLiteDialect{},
		DB:              db,
		MigrationSource: source.StringSource{},
	}

	svc, err := NewService(context.Background(), base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if svc.Config().ErrorHookTimeout != DefaultErrorHookTimeout {
		t.Fatalf("expected default error hook timeout %v, got %v", DefaultErrorHookTimeout, svc.Config().ErrorHookTimeout)
	}

	neg := base
	neg.ErrorHookTimeout = -time.Second
	if _, err := NewService(context.Background(), neg); err == nil {
		t.Fatal("expected error for negative ErrorHookTimeout")
	}

	nilRun := base
	nilRun.Hooks = Hooks{BeforeEachDown: []Hook{{Name: "missing-run"}}}
	if _, err := NewService(context.Background(), nilRun); err == nil || !strings.Contains(err.Error(), string(HookBeforeEachDown)) {
		t.Fatalf("expected nil run validation error for beforeEachDown, got: %v", err)
	}
}

func TestHooksFullUpDownOrderAndEventSnapshots(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__create_items.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER PRIMARY KEY, val TEXT);", "DROP TABLE items;"),
		},
		{
			Filename: "V2__seed_items.sql",
			Source:   migrationSQL("INSERT INTO items (id, val) VALUES (1, 'v2');", "DELETE FROM items WHERE id = 1;"),
		},
	}

	var trace []string
	record := func(phase HookPhase) Hook {
		return Hook{
			Name: string(phase),
			Run: func(ctx context.Context, ev HookEvent) error {
				if ev.Phase != phase {
					return fmt.Errorf("phase mismatch: got %s want %s", ev.Phase, phase)
				}
				if ev.DB == nil {
					return errors.New("expected non-nil DB executor")
				}
				if ev.Dialect != dialect.NameSQLite || ev.SchemaName != "migration_schema" || ev.DataSource != "shard_0" {
					return fmt.Errorf("unexpected metadata: %+v", ev)
				}
				wantDir := DirectionUp
				if strings.Contains(string(phase), "Down") {
					wantDir = DirectionDown
				}
				if ev.Direction != wantDir {
					return fmt.Errorf("direction mismatch for %s: got %v want %v", phase, ev.Direction, wantDir)
				}
				// Mutate snapshots to ensure caller mutations do not leak to subsequent hooks.
				if len(ev.Planned) > 0 {
					ev.Planned[0].Version = "mutated"
				}
				if len(ev.Applied) > 0 {
					ev.Applied[0].Version = "mutated"
				}
				label := string(phase)
				if ev.Migration != nil {
					label += ":" + ev.Migration.Version
				}
				trace = append(trace, fmt.Sprintf("%s(planned=%d,applied=%d)", label, len(ev.Planned), len(ev.Applied)))
				return nil
			},
		}
	}

	hooks := Hooks{
		BeforeUp:       []Hook{record(HookBeforeUp)},
		BeforeEachUp:   []Hook{record(HookBeforeEachUp)},
		AfterEachUp:    []Hook{record(HookAfterEachUp)},
		AfterUp:        []Hook{record(HookAfterUp)},
		BeforeDown:     []Hook{record(HookBeforeDown)},
		BeforeEachDown: []Hook{record(HookBeforeEachDown)},
		AfterEachDown:  []Hook{record(HookAfterEachDown)},
		AfterDown:      []Hook{record(HookAfterDown)},
	}

	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.Up(); err != nil {
		t.Fatalf("up: %v", err)
	}
	if err := svc.Down("", true); err != nil {
		t.Fatalf("down: %v", err)
	}

	want := []string{
		"beforeUp(planned=2,applied=0)",
		"beforeEachUp:1(planned=2,applied=0)",
		"afterEachUp:1(planned=2,applied=0)",
		"beforeEachUp:2(planned=2,applied=1)",
		"afterEachUp:2(planned=2,applied=1)",
		"afterUp(planned=2,applied=2)",
		"beforeDown(planned=2,applied=0)",
		"beforeEachDown:2(planned=2,applied=0)",
		"afterEachDown:2(planned=2,applied=0)",
		"beforeEachDown:1(planned=2,applied=1)",
		"afterEachDown:1(planned=2,applied=1)",
		"afterDown(planned=2,applied=2)",
	}
	if strings.Join(trace, "\n") != strings.Join(want, "\n") {
		t.Fatalf("hook trace mismatch: got %q, want %q", strings.Join(trace, "\n"), strings.Join(want, "\n"))
	}
}

func TestHooksSkippedOnEmptyPlan(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		},
	}

	called := 0
	prepared := 0
	countHook := Hook{
		Name: "count",
		Prepare: func(context.Context, bool) error {
			prepared++
			return errors.New("prepare must not run on empty plan")
		},
		Run: func(ctx context.Context, ev HookEvent) error {
			called++
			return nil
		},
	}

	// First apply V1 without hooks.
	baseSvc := newSQLiteHookService(t, context.Background(), db, files, Hooks{}, false, nil)
	if err := baseSvc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := baseSvc.Up(); err != nil {
		t.Fatalf("initial up: %v", err)
	}

	// Second Up has empty plan -> zero hooks executed, zero dry-run output.
	hooks := Hooks{
		BeforeUp:         []Hook{countHook},
		BeforeEachUp:     []Hook{countHook},
		AfterEachUp:      []Hook{countHook},
		AfterEachUpError: []Hook{countHook},
		AfterUp:          []Hook{countHook},
		AfterUpError:     []Hook{countHook},
		BeforeDown:       []Hook{countHook},
		AfterDown:        []Hook{countHook},
	}
	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
	if err := svc.Up(); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if called != 0 {
		t.Fatalf("expected 0 hook calls on empty up plan, got %d", called)
	}

	var dryBuf bytes.Buffer
	drySvc := newSQLiteHookService(t, context.Background(), db, files, hooks, true, &dryBuf)
	if err := drySvc.Up(); err != nil {
		t.Fatalf("dry-run empty up: %v", err)
	}
	if dryBuf.Len() != 0 || called != 0 {
		t.Fatalf("expected empty dry-run output and 0 calls, got output=%q calls=%d", dryBuf.String(), called)
	}

	// Down to V1 (nothing newer than V1) has empty plan -> zero hooks executed or prepared.
	if err := svc.Down("1", false); err != nil {
		t.Fatalf("empty down: %v", err)
	}
	if called != 0 || prepared != 0 {
		t.Fatalf("expected 0 hook calls and 0 prepares on empty plan, got called=%d prepared=%d", called, prepared)
	}
}

func TestHooksUnknownPhaseReturnsError(t *testing.T) {
	var h Hooks
	if _, err := h.forPhase(HookPhase("unknownPhase")); err == nil || !strings.Contains(err.Error(), "unknown hook phase") {
		t.Fatalf("expected unknown hook phase error, got: %v", err)
	}
}

func TestBeforeRunFailureAbortsWithoutErrorHook(t *testing.T) {
	for _, dir := range []string{parser.DirectionUpName, parser.DirectionDownName} {
		t.Run(dir, func(t *testing.T) {
			db := openHookTestSQLite(t)
			files := []source.Migration{
				{
					Filename: "V1__init.sql",
					Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
				},
			}
			setupSvc := newSQLiteHookService(t, context.Background(), db, files, Hooks{}, false, nil)
			if err := setupSvc.Create(); err != nil {
				t.Fatalf("create: %v", err)
			}
			if dir == parser.DirectionDownName {
				if err := setupSvc.Up(); err != nil {
					t.Fatalf("setup up: %v", err)
				}
			}

			wantErr := errors.New("precondition failed")
			errorHookCalled := false
			eachCalled := false
			hooks := Hooks{}
			if dir == parser.DirectionUpName {
				hooks.BeforeUp = []Hook{{Run: func(context.Context, HookEvent) error { return wantErr }}}
				hooks.BeforeEachUp = []Hook{{Run: func(context.Context, HookEvent) error { eachCalled = true; return nil }}}
				hooks.AfterUpError = []Hook{{Run: func(context.Context, HookEvent) error { errorHookCalled = true; return nil }}}
			} else {
				hooks.BeforeDown = []Hook{{Run: func(context.Context, HookEvent) error { return wantErr }}}
				hooks.BeforeEachDown = []Hook{{Run: func(context.Context, HookEvent) error { eachCalled = true; return nil }}}
				hooks.AfterDownError = []Hook{{Run: func(context.Context, HookEvent) error { errorHookCalled = true; return nil }}}
			}

			svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
			var err error
			if dir == parser.DirectionUpName {
				err = svc.Up()
			} else {
				err = svc.Down("", true)
			}
			if !errors.Is(err, wantErr) {
				t.Fatalf("expected %v, got %v", wantErr, err)
			}
			if eachCalled || errorHookCalled {
				t.Fatalf("expected neither each hook nor error hook to run: each=%v errHook=%v", eachCalled, errorHookCalled)
			}
		})
	}
}

func TestBeforeEachFailureSkipsEachErrorHookButTriggersRunErrorHook(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__one.sql",
			Source:   migrationSQL("CREATE TABLE t1 (id INTEGER);", "DROP TABLE t1;"),
		},
		{
			Filename: "V2__two.sql",
			Source:   migrationSQL("CREATE TABLE t2 (id INTEGER);", "DROP TABLE t2;"),
		},
	}

	wantErr := errors.New("beforeEach v2 failed")
	var events []string
	var runErrEvent HookEvent
	hooks := Hooks{
		BeforeEachUp: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				events = append(events, "beforeEachUp:"+ev.Migration.Version)
				if ev.Migration.Version == "2" {
					// Write inside step tx; rollback must revert this.
					if _, err := ev.DB.ExecContext(ctx, "CREATE TABLE should_rollback (id INTEGER);"); err != nil {
						return err
					}
					return wantErr
				}
				return nil
			},
		}},
		AfterEachUpError: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				events = append(events, "afterEachUpError:"+ev.Migration.Version)
				return nil
			},
		}},
		AfterUpError: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				events = append(events, "afterUpError:"+ev.Migration.Version)
				runErrEvent = ev
				return nil
			},
		}},
	}

	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	err := svc.Up()
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}

	wantEvents := []string{"beforeEachUp:1", "beforeEachUp:2", "afterUpError:2"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("events mismatch: got %v, want %v", events, wantEvents)
	}
	if len(runErrEvent.Applied) != 1 || runErrEvent.Applied[0].Version != "1" {
		t.Fatalf("expected Applied=[V1], got %+v", runErrEvent.Applied)
	}
	if runErrEvent.Migration == nil || runErrEvent.Migration.Version != "2" {
		t.Fatalf("expected failed Migration=V2, got %+v", runErrEvent.Migration)
	}

	// Verify V2's beforeEachUp table creation was rolled back.
	var count int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='should_rollback'").Scan(&count); err != nil {
		t.Fatalf("inspect sqlite_master: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected beforeEachUp table to roll back, got count=%d", count)
	}
}

func TestAfterEachSharesTransactionAndRunsBeforeHistoryWrite(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__create_accounts.sql",
			Source:   migrationSQL("CREATE TABLE accounts (id INTEGER PRIMARY KEY, balance INTEGER);", "DROP TABLE accounts;"),
		},
	}

	// Audit table created beforehand so error hook can write using a new connection.
	if _, err := db.Exec("CREATE TABLE hook_audit (phase TEXT, version TEXT);"); err != nil {
		t.Fatalf("create audit table: %v", err)
	}

	var historyCountDuringAfterEach int
	afterEachErr := errors.New("post-step verification failed")
	var errorOrder []string

	hooks := Hooks{
		AfterEachUp: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				// Must see uncommitted table from the same transaction.
				if _, err := ev.DB.ExecContext(ctx, "INSERT INTO accounts (id, balance) VALUES (1, 100);"); err != nil {
					return fmt.Errorf("shared tx insert failed: %w", err)
				}
				// History row must NOT be inserted until after afterEachUp succeeds.
				rows, err := ev.DB.QueryContext(ctx, "SELECT count(*) FROM migration_schema WHERE version = '1'")
				if err != nil {
					return err
				}
				defer rows.Close()
				if rows.Next() {
					if err := rows.Scan(&historyCountDuringAfterEach); err != nil {
						return err
					}
				}
				return afterEachErr
			},
		}},
		AfterEachUpError: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				errorOrder = append(errorOrder, "afterEachUpError")
				// Must run on a new connection after rollback, so writing to hook_audit succeeds.
				_, err := ev.DB.ExecContext(ctx, "INSERT INTO hook_audit (phase, version) VALUES (?, ?)", string(ev.Phase), ev.Migration.Version)
				return err
			},
		}},
		AfterUpError: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				errorOrder = append(errorOrder, "afterUpError")
				_, err := ev.DB.ExecContext(ctx, "INSERT INTO hook_audit (phase, version) VALUES (?, ?)", string(ev.Phase), ev.Migration.Version)
				return err
			},
		}},
	}

	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	err := svc.Up()
	if !errors.Is(err, afterEachErr) {
		t.Fatalf("expected %v, got %v", afterEachErr, err)
	}
	if historyCountDuringAfterEach != 0 {
		t.Fatalf("expected history row count 0 during afterEachUp, got %d", historyCountDuringAfterEach)
	}
	if strings.Join(errorOrder, ",") != "afterEachUpError,afterUpError" {
		t.Fatalf("unexpected error hook order: %v", errorOrder)
	}

	// Both accounts table and migration_schema row must have rolled back.
	var tblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='accounts'").Scan(&tblCount); err != nil {
		t.Fatalf("check accounts table: %v", err)
	}
	if tblCount != 0 {
		t.Fatalf("expected accounts table rolled back, got %d", tblCount)
	}
	var histCount int
	if err := db.QueryRow("SELECT count(*) FROM migration_schema").Scan(&histCount); err != nil {
		t.Fatalf("check history: %v", err)
	}
	if histCount != 0 {
		t.Fatalf("expected 0 history rows after afterEachUp failure, got %d", histCount)
	}

	// Both error hooks must have committed their audit records on fresh connections.
	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM hook_audit").Scan(&auditCount); err != nil {
		t.Fatalf("check audit: %v", err)
	}
	if auditCount != 2 {
		t.Fatalf("expected 2 audit rows from error hooks, got %d", auditCount)
	}
}

func TestClickHouseAfterEachFailureDoesNotWriteHistory(t *testing.T) {
	mig := source.Migration{Filename: "V1__init.sql", Source: migrationSQL("SELECT 1;", "SELECT 2;")}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock new: %v", err)
	}
	defer db.Close()

	selectSQL, _ := dialect.ClickHouseDialect{}.SelectSchemaSQL("migration_schema")
	mock.ExpectQuery(regexp.QuoteMeta(selectSQL)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "version", "filename", "hash", "status", "created_at"}))
	mock.ExpectExec(regexp.QuoteMeta("SELECT 1;")).WillReturnResult(sqlmock.NewResult(0, 1))
	// Notably NO ExpectExec for insertSQL because afterEachUp fails before history write.

	wantErr := errors.New("clickhouse afterEach failed")
	svc, err := NewService(context.Background(), Config{
		Dialect:         dialect.ClickHouseDialect{},
		DB:              db,
		Logger:          logger.NoopLogger{},
		SchemaName:      "migration_schema",
		MigrationSource: source.StringSource{Migrations: []source.Migration{mig}},
		Hooks: Hooks{
			AfterEachUp: []Hook{{Run: func(context.Context, HookEvent) error { return wantErr }}},
		},
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	if err := svc.Up(); !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestAfterRunFailureReturnsErrorWithoutRollbackOrErrorHook(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE keep_me (id INTEGER);", "DROP TABLE keep_me;"),
		},
	}

	wantErr := errors.New("afterUp failed")
	errorHookCalled := false
	hooks := Hooks{
		AfterUp:      []Hook{{Run: func(context.Context, HookEvent) error { return wantErr }}},
		AfterUpError: []Hook{{Run: func(context.Context, HookEvent) error { errorHookCalled = true; return nil }}},
	}

	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	err := svc.Up()
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
	if errorHookCalled {
		t.Fatal("afterUpError must not run when afterUp fails")
	}

	// Committed migration must remain committed.
	var tblCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='keep_me'").Scan(&tblCount); err != nil {
		t.Fatalf("check table: %v", err)
	}
	if tblCount != 1 {
		t.Fatalf("expected committed table to remain, got %d", tblCount)
	}
}

func TestContextCancelStillTriggersErrorHooksWithWithoutCancelAndTimeout(t *testing.T) {
	db := openHookTestSQLite(t)
	if _, err := db.Exec("CREATE TABLE cancel_audit (phase TEXT);"); err != nil {
		t.Fatalf("create cancel_audit: %v", err)
	}

	files := []source.Migration{
		{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var seen []string
	hooks := Hooks{
		AfterEachUp: []Hook{{
			Run: func(hookCtx context.Context, ev HookEvent) error {
				cancel()
				return context.Canceled
			},
		}},
		AfterEachUpError: []Hook{{
			Run: func(hookCtx context.Context, ev HookEvent) error {
				if hookCtx.Err() != nil {
					return fmt.Errorf("expected active detached hookCtx, got err=%v", hookCtx.Err())
				}
				if _, hasDeadline := hookCtx.Deadline(); !hasDeadline {
					return errors.New("expected bounded deadline on error hook ctx")
				}
				if !ev.Canceled {
					return errors.New("expected ev.Canceled=true")
				}
				seen = append(seen, string(ev.Phase))
				_, err := ev.DB.ExecContext(hookCtx, "INSERT INTO cancel_audit (phase) VALUES (?)", string(ev.Phase))
				return err
			},
		}},
		AfterUpError: []Hook{{
			Run: func(hookCtx context.Context, ev HookEvent) error {
				if hookCtx.Err() != nil {
					return fmt.Errorf("expected active detached hookCtx, got err=%v", hookCtx.Err())
				}
				if !ev.Canceled {
					return errors.New("expected ev.Canceled=true")
				}
				seen = append(seen, string(ev.Phase))
				_, err := ev.DB.ExecContext(hookCtx, "INSERT INTO cancel_audit (phase) VALUES (?)", string(ev.Phase))
				return err
			},
		}},
	}

	svc, err := NewService(ctx, Config{
		Dialect:          dialect.SQLiteDialect{},
		DB:               db,
		Logger:           logger.NoopLogger{},
		SchemaName:       "migration_schema",
		MigrationSource:  source.StringSource{Migrations: files},
		Hooks:            hooks,
		ErrorHookTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	err = svc.Up()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if strings.Join(seen, ",") != "afterEachUpError,afterUpError" {
		t.Fatalf("unexpected error hooks seen: %v", seen)
	}

	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM cancel_audit").Scan(&auditCount); err != nil {
		t.Fatalf("check cancel_audit: %v", err)
	}
	if auditCount != 2 {
		t.Fatalf("expected 2 cancel_audit rows, got %d", auditCount)
	}
}

func TestErrorHooksDecoupledFromDBConnAndAggregateErrors(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		},
	}

	stepErr := errors.New("step failure before db drop")
	localSecondRan := false
	localRunRan := false

	hooks := Hooks{
		AfterEachUp: []Hook{{
			Run: func(ctx context.Context, ev HookEvent) error {
				// Simulate DB / SSH tunnel drop before error hooks run.
				_ = db.Close()
				return stepErr
			},
		}},
		AfterEachUpError: []Hook{
			{
				Name: "db-error-hook",
				Run: func(ctx context.Context, ev HookEvent) error {
					_, err := ev.DB.ExecContext(ctx, "SELECT 1")
					return err
				},
			},
			{
				Name: "local-alert-hook",
				Run: func(ctx context.Context, ev HookEvent) error {
					localSecondRan = true
					return nil
				},
			},
		},
		AfterUpError: []Hook{
			{
				Name: "local-run-alert",
				Run: func(ctx context.Context, ev HookEvent) error {
					localRunRan = true
					return nil
				},
			},
		},
	}

	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	err := svc.Up()
	if !errors.Is(err, stepErr) {
		t.Fatalf("expected original stepErr preserved, got: %v", err)
	}
	if !strings.Contains(err.Error(), "db-error-hook") {
		t.Fatalf("expected DB error hook failure aggregated, got: %v", err)
	}
	if !localSecondRan || !localRunRan {
		t.Fatalf("expected DB-independent error hooks to still execute: localSecond=%v localRun=%v", localSecondRan, localRunRan)
	}
}

func TestHookPanicsAreSanitized(t *testing.T) {
	db := openHookTestSQLite(t)
	db.SetMaxOpenConns(1)
	files := []source.Migration{
		{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		},
	}

	const payload = "private panic detail"
	svc := newSQLiteHookService(t, context.Background(), db, files, Hooks{
		BeforeUp: []Hook{{
			Name: "panicky",
			Run: func(ctx context.Context, event HookEvent) error {
				rows, err := event.DB.QueryContext(ctx, "SELECT 1")
				if err != nil {
					return err
				}
				defer rows.Close()
				panic(payload)
			},
		}},
	}, false, nil)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	err := svc.Up()
	if err == nil || !strings.Contains(err.Error(), "hook panicked") {
		t.Fatalf("expected a hook panic error, got %v", err)
	}
	if strings.Contains(err.Error(), payload) {
		t.Fatalf("panic payload leaked into error: %v", err)
	}

	prepSvc := newSQLiteHookService(t, context.Background(), db, files, Hooks{
		BeforeUp: []Hook{{
			Name: "panicky-prepare",
			Prepare: func(context.Context, bool) error {
				panic(payload)
			},
			Run: func(context.Context, HookEvent) error { return nil },
		}},
	}, false, nil)
	prepErr := prepSvc.Up()
	if prepErr == nil {
		t.Fatal("expected error on prepare panic")
	}
	if strings.Contains(prepErr.Error(), payload) {
		t.Fatalf("prepare panic payload leaked into error: %v", prepErr)
	}
}

func TestHooksDryRunSkipsExecutionAndPrintsOrderedPlan(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{
		{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		},
	}

	var prepareDryFlags []bool
	ran := false
	makeHook := func(name, desc string) Hook {
		return Hook{
			Name:        name,
			Description: desc,
			Prepare: func(ctx context.Context, dryRun bool) error {
				prepareDryFlags = append(prepareDryFlags, dryRun)
				return nil
			},
			Run: func(ctx context.Context, ev HookEvent) error {
				ran = true
				return nil
			},
		}
	}

	hooks := Hooks{
		BeforeUp:         []Hook{makeHook("notify-start", "command")},
		BeforeEachUp:     []Hook{makeHook("audit-begin", "sql: hooks/audit_begin.sql")},
		AfterEachUp:      []Hook{makeHook("verify-step", "script: hooks/verify_step.ts")},
		AfterEachUpError: []Hook{makeHook("step-err", "sql: hooks/step_err.sql")},
		AfterUp:          []Hook{makeHook("refresh-views", "sql: hooks/refresh_views.sql")},
		AfterUpError:     []Hook{makeHook("run-err", "command")},
	}

	var buf bytes.Buffer
	svc := newSQLiteHookService(t, context.Background(), db, files, hooks, true, &buf)
	if err := svc.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.Up(); err != nil {
		t.Fatalf("dry-run up: %v", err)
	}
	if ran {
		t.Fatal("dry-run must not execute any hook Run callback")
	}
	if len(prepareDryFlags) != 6 {
		t.Fatalf("expected all 6 up-direction hooks prepared, got %d", len(prepareDryFlags))
	}
	for i, flag := range prepareDryFlags {
		if !flag {
			t.Fatalf("expected Prepare dryRun=true for hook %d", i)
		}
	}

	got := buf.String()
	wantLines := []string{
		"-- hook beforeUp: notify-start (command) (not executed)",
		"-- hook beforeEachUp: audit-begin (sql: hooks/audit_begin.sql) (not executed)",
		"-- +migrate Up",
		"CREATE TABLE items (id INTEGER);",
		"-- hook afterEachUp: verify-step (script: hooks/verify_step.ts) (not executed)",
		"-- hook afterUp: refresh-views (sql: hooks/refresh_views.sql) (not executed)",
	}
	if strings.TrimSpace(got) != strings.Join(wantLines, "\n") {
		t.Fatalf("dry-run plan mismatch: got %q, want %q", got, strings.Join(wantLines, "\n"))
	}
	if strings.Contains(got, "step-err") || strings.Contains(got, "run-err") {
		t.Fatalf("dry-run output must not include error hooks: %s", got)
	}
}

func TestNormalHookCancelReturningNilStillCancelsPhase(t *testing.T) {
	t.Run("beforeUp", func(t *testing.T) {
		db := openHookTestSQLite(t)
		files := []source.Migration{{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		errHookRan := false
		svc := newSQLiteHookService(t, ctx, db, files, Hooks{
			BeforeUp: []Hook{{
				Name: "cancel-and-nil",
				Run: func(context.Context, HookEvent) error {
					cancel()
					return nil
				},
			}},
			AfterUpError: []Hook{{
				Run: func(context.Context, HookEvent) error {
					errHookRan = true
					return nil
				},
			}},
		}, false, nil)
		if err := svc.Create(); err != nil {
			t.Fatalf("create: %v", err)
		}
		err := svc.Up()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got: %v", err)
		}
		if errHookRan {
			t.Fatal("afterUpError must not run when beforeUp cancels context")
		}
	})

	t.Run("afterUp", func(t *testing.T) {
		db := openHookTestSQLite(t)
		files := []source.Migration{{
			Filename: "V1__init.sql",
			Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
		}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		errHookRan := false
		svc := newSQLiteHookService(t, ctx, db, files, Hooks{
			AfterUp: []Hook{{
				Name: "cancel-and-nil",
				Run: func(context.Context, HookEvent) error {
					cancel()
					return nil
				},
			}},
			AfterUpError: []Hook{{
				Run: func(context.Context, HookEvent) error {
					errHookRan = true
					return nil
				},
			}},
		}, false, nil)
		if err := svc.Create(); err != nil {
			t.Fatalf("create: %v", err)
		}
		err := svc.Up()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from afterUp, got: %v", err)
		}
		if errHookRan {
			t.Fatal("afterUpError must not run when afterUp cancels context")
		}
	})
}

func TestHookErrorsAreSanitizedWhilePreservingUnwrap(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{{
		Filename: "V1__init.sql",
		Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
	}}
	setup := newSQLiteHookService(t, context.Background(), db, files, Hooks{}, false, nil)
	if err := setup.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}

	const sensitive = "rejected-business-value-9981"
	rawRunErr := errors.New("db constraint failed for " + sensitive)
	runSvc := newSQLiteHookService(t, context.Background(), db, files, Hooks{
		BeforeUp: []Hook{{
			Name: "validate",
			Run:  func(context.Context, HookEvent) error { return rawRunErr },
		}},
	}, false, nil)
	err := runSvc.Up()
	if !errors.Is(err, rawRunErr) {
		t.Fatalf("expected errors.Is to match rawRunErr, got: %v", err)
	}
	if strings.Contains(err.Error(), sensitive) {
		t.Fatalf("raw hook error leaked into Error(): %v", err)
	}

	rawPrepErr := errors.New("unreadable fixture " + sensitive)
	prepSvc := newSQLiteHookService(t, context.Background(), db, files, Hooks{
		BeforeUp: []Hook{{
			Name:    "prep",
			Prepare: func(context.Context, bool) error { return rawPrepErr },
			Run:     func(context.Context, HookEvent) error { return nil },
		}},
	}, false, nil)
	prepErr := prepSvc.Up()
	if !errors.Is(prepErr, rawPrepErr) {
		t.Fatalf("expected errors.Is to match rawPrepErr, got: %v", prepErr)
	}
	if strings.Contains(prepErr.Error(), sensitive) {
		t.Fatalf("raw prepare error leaked into Error(): %v", prepErr)
	}
}

func TestHookOutputRedactsAbsolutePaths(t *testing.T) {
	unixPath := strings.Join([]string{"", "local workspace", "audit.sql"}, "/")
	windowsPath := strings.Join([]string{"C:", "local workspace", "audit.sql"}, string('\\'))
	uncPath := strings.Join([]string{"", "", "host", "local workspace", "audit.sql"}, string('\\'))
	for _, tc := range []struct {
		name string
		path string
	}{
		{name: "Unix", path: unixPath},
		{name: "Windows drive", path: windowsPath},
		{name: "Windows UNC", path: uncPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hook := Hook{
				Name:        tc.path,
				Description: "sql: \"" + tc.path + "\"",
			}
			for _, got := range []string{
				wrapHookError("", HookBeforeUp, hook, errors.New("synthetic failure")).Error(),
				formatDryRunHookLine(HookBeforeUp, hook),
			} {
				if strings.Contains(got, "local workspace") || !strings.Contains(got, "[redacted]") {
					t.Errorf("expected redacted hook metadata, got %q", got)
				}
			}
		})
	}

	hook := Hook{Name: "validate", Description: "sql: hooks/audit.sql"}
	if got := formatDryRunHookLine(HookBeforeUp, hook); !strings.Contains(got, "validate (sql: hooks/audit.sql)") {
		t.Errorf("expected safe name and relative path, got %q", got)
	}
}

func TestCanceledHookDiscardsLazyConnection(t *testing.T) {
	db := openHookTestSQLite(t)
	files := []source.Migration{{
		Filename: "V1__init.sql",
		Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
	}}
	setup := newSQLiteHookService(t, context.Background(), db, files, Hooks{}, false, nil)
	if err := setup.Create(); err != nil {
		t.Fatalf("create: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc := newSQLiteHookService(t, ctx, db, files, Hooks{
		BeforeUp: []Hook{{
			Name: "open-tx-then-cancel",
			Run: func(hookCtx context.Context, ev HookEvent) error {
				if _, err := ev.DB.ExecContext(hookCtx, "BEGIN"); err != nil {
					return err
				}
				cancel()
				return nil
			},
		}},
	}, false, nil)
	if err := svc.Up(); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}

	// If the canceled connection was discarded instead of returned with an open
	// BEGIN transaction, a new transaction on the pool succeeds immediately.
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected clean connection from pool after canceled hook, got: %v", err)
	}
	if _, err := tx.Exec("CREATE TABLE verify_clean (id INTEGER);"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("expected clean write on fresh tx, got: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit clean tx: %v", err)
	}
}
