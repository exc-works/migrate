package migrate

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/exc-works/migrate/internal/source"
)

func TestErrorHooksWaitForCanceledTransactionRollback(t *testing.T) {
	t.Run("discard connection without session reset", func(t *testing.T) {
		testErrorHooksWaitForCanceledTransactionRollback(t, false)
	})
	t.Run("reuse valid resettable connection", func(t *testing.T) {
		testErrorHooksWaitForCanceledTransactionRollback(t, true)
	})
}

func testErrorHooksWaitForCanceledTransactionRollback(t *testing.T, canReuse bool) {
	t.Helper()
	gate := rollbackGate{
		started:  make(chan struct{}),
		release:  make(chan struct{}),
		finished: make(chan struct{}),
		canReuse: canReuse,
	}
	db := sql.OpenDB(gate)
	defer db.Close()
	release := sync.OnceFunc(func() { close(gate.release) })
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	early := make(chan HookPhase, 2)
	var phases []HookPhase
	record := func(_ context.Context, event HookEvent) error {
		select {
		case <-gate.finished:
		default:
			early <- event.Phase
		}
		phases = append(phases, event.Phase)
		return nil
	}
	files := []source.Migration{{
		Filename: "V1__create.sql",
		Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
	}}
	svc := newSQLiteHookService(t, ctx, db, files, Hooks{
		AfterEachUp: []Hook{{Run: func(ctx context.Context, _ HookEvent) error {
			cancel()
			<-gate.started
			return ctx.Err()
		}}},
		AfterEachUpError: []Hook{{Run: record}},
		AfterUpError:     []Hook{{Run: record}},
	}, false, nil)

	done := make(chan error, 1)
	go func() { done <- svc.Up() }()
	select {
	case <-gate.started:
	case err := <-done:
		t.Fatalf("up returned before rollback started: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("driver rollback did not start")
	}
	select {
	case phase := <-early:
		t.Errorf("%s ran while driver rollback was blocked", phase)
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("up did not return after rollback completed")
	}
	if len(phases) != 2 || phases[0] != HookAfterEachUpError || phases[1] != HookAfterUpError {
		t.Fatalf("unexpected error hook order: %v", phases)
	}
	if reused := db.Stats().Idle == 1; reused != canReuse {
		t.Errorf("rolled-back connection reuse = %v, want %v", reused, canReuse)
	}
}

type rollbackGate struct {
	started  chan struct{}
	release  chan struct{}
	finished chan struct{}
	canReuse bool
}

func (g rollbackGate) Driver() driver.Driver { return g }
func (g rollbackGate) Open(string) (driver.Conn, error) {
	if g.canReuse {
		return resettableRollbackConn{rollbackGate: g}, nil
	}
	return g, nil
}
func (g rollbackGate) Connect(context.Context) (driver.Conn, error) { return g.Open("") }
func (g rollbackGate) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (g rollbackGate) Close() error              { return nil }
func (g rollbackGate) Begin() (driver.Tx, error) { return g, nil }
func (g rollbackGate) Commit() error             { return nil }
func (g rollbackGate) Rollback() error {
	close(g.started)
	<-g.release
	close(g.finished)
	return nil
}

func (g rollbackGate) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}

func (g rollbackGate) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return emptyHistoryRows{}, nil
}

type resettableRollbackConn struct{ rollbackGate }

func (resettableRollbackConn) ResetSession(context.Context) error { return nil }
func (resettableRollbackConn) IsValid() bool                      { return true }

type emptyHistoryRows struct{}

func (emptyHistoryRows) Columns() []string {
	return []string{"id", "version", "filename", "hash", "status", "created_at"}
}
func (emptyHistoryRows) Close() error              { return nil }
func (emptyHistoryRows) Next([]driver.Value) error { return io.EOF }

func TestHookPanicClosesOutstandingQueryRows(t *testing.T) {
	for _, phase := range []HookPhase{HookBeforeUp, HookBeforeEachUp, HookAfterUpError} {
		t.Run(string(phase), func(t *testing.T) {
			db := openHookTestSQLite(t)
			db.SetMaxOpenConns(1)
			files := []source.Migration{{
				Filename: "V1__create.sql",
				Source:   migrationSQL("CREATE TABLE items (id INTEGER);", "DROP TABLE items;"),
			}}
			activeRows := make(chan *sql.Rows, 1)
			queryAndPanic := Hook{Run: func(_ context.Context, event HookEvent) error {
				rows, err := event.DB.QueryContext(context.Background(), "SELECT 1")
				if err != nil {
					return err
				}
				activeRows <- rows
				panic("private panic detail")
			}}
			var hooks Hooks
			switch phase {
			case HookBeforeUp:
				hooks.BeforeUp = []Hook{queryAndPanic}
			case HookBeforeEachUp:
				files[0].Filename = "V1__create.js"
				files[0].Source = "export const config = { transaction: false }; export function up() {}"
				hooks.BeforeEachUp = []Hook{queryAndPanic}
			case HookAfterUpError:
				hooks.BeforeEachUp = []Hook{{Run: func(context.Context, HookEvent) error {
					return errors.New("step failed")
				}}}
				hooks.AfterUpError = []Hook{queryAndPanic}
			}
			svc := newSQLiteHookService(t, context.Background(), db, files, hooks, false, nil)
			if err := svc.Create(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- svc.Up() }()

			var rows *sql.Rows
			select {
			case rows = <-activeRows:
			case <-time.After(5 * time.Second):
				select {
				case err := <-done:
					t.Fatalf("up returned before the hook queried: %v", err)
				default:
				}
				t.Fatal("hook did not query")
			}
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "hook panicked") ||
					strings.Contains(err.Error(), "private panic detail") {
					t.Fatalf("expected sanitized hook panic, got %v", err)
				}
				if rows.Next() {
					t.Error("hook query rows are still open")
				}
			case <-time.After(5 * time.Second):
				_ = rows.Close()
				t.Fatal("up did not return with outstanding query rows")
			}
		})
	}
}
