package migrate

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/exc-works/migrate/internal/parser"
	"github.com/exc-works/migrate/internal/script"
)

// DefaultErrorHookTimeout is the fallback timeout applied to error hooks when
// Config.ErrorHookTimeout is left at zero.
const DefaultErrorHookTimeout = 30 * time.Second

// Direction identifies whether migrations are being applied (DirectionUp) or
// rolled back (DirectionDown).
type Direction = parser.Direction

// Canonical migration execution directions.
const (
	DirectionUp   = parser.DirectionUp
	DirectionDown = parser.DirectionDown
)

// HookPhase identifies one of the 12 run-level or per-step lifecycle hook points.
type HookPhase string

// Lifecycle hook phase identifiers for Up and Down runs.
const (
	HookBeforeUp           HookPhase = "beforeUp"
	HookAfterUp            HookPhase = "afterUp"
	HookAfterUpError       HookPhase = "afterUpError"
	HookBeforeEachUp       HookPhase = "beforeEachUp"
	HookAfterEachUp        HookPhase = "afterEachUp"
	HookAfterEachUpError   HookPhase = "afterEachUpError"
	HookBeforeDown         HookPhase = "beforeDown"
	HookAfterDown          HookPhase = "afterDown"
	HookAfterDownError     HookPhase = "afterDownError"
	HookBeforeEachDown     HookPhase = "beforeEachDown"
	HookAfterEachDown      HookPhase = "afterEachDown"
	HookAfterEachDownError HookPhase = "afterEachDownError"
)

// DBExecutor reuses the narrow database execution interface implemented by
// *sql.Tx, *sql.Conn, *sql.DB, and the per-hook executor.
type DBExecutor = script.Database

// HookEvent carries lifecycle metadata and execution context for a hook call.
type HookEvent struct {
	// Phase is the lifecycle point currently being executed.
	Phase HookPhase
	// Direction indicates whether the run is applying (DirectionUp) or rolling back (DirectionDown).
	Direction Direction
	// Dialect is the canonical database dialect name (for example "postgres" or "sqlite").
	Dialect string
	// SchemaName is the migration history table name.
	SchemaName string
	// DataSource is the logical target name in multi-database runs, or empty in single-database runs.
	DataSource string
	// DB executes SQL for the duration of this callback. Step-level normal hooks
	// share the active transaction or connection. Run-level and error hooks
	// acquire a dedicated connection on first use. Outstanding rows are closed
	// when the callback ends.
	DB DBExecutor
	// Planned is a snapshot of all migrations scheduled for this Up/Down run.
	Planned []Migration
	// Applied is a snapshot of migrations already committed in this run prior to this event.
	Applied []Migration
	// Migration is the current step for Each-level hooks, or the failing step for Run-level error hooks.
	Migration *Migration
	// Err is the triggering migration or step error for error hooks, and nil for normal hooks.
	Err error
	// Canceled reports whether an error hook was triggered after context cancellation.
	Canceled bool
}

// HookFunc executes a single lifecycle hook callback.
type HookFunc func(ctx context.Context, event HookEvent) error

// Hook defines a single lifecycle hook callback with optional display metadata
// and static preparation logic.
type Hook struct {
	// Name is an optional label shown in logs, errors, and --dry-run output.
	Name string
	// Description is optional extra detail shown in --dry-run output (such as a relative path or kind).
	Description string
	// Prepare optionally validates or compiles hook resources before execution begins.
	// When dryRun is true, Prepare must perform static checks only without executing side effects.
	Prepare func(ctx context.Context, dryRun bool) error
	// Run executes the hook body when its lifecycle phase fires. Required.
	Run HookFunc
}

// Hooks groups ordered lifecycle hooks for all 12 Up and Down phases.
type Hooks struct {
	// BeforeUp runs once before the first planned Up migration, outside any migration transaction.
	BeforeUp []Hook
	// AfterUp runs once after all planned Up migrations commit, outside any migration transaction.
	AfterUp []Hook
	// AfterUpError runs after an Up step fails or is canceled once BeforeUp has succeeded.
	AfterUpError []Hook
	// BeforeEachUp runs inside each Up step transaction/connection before executing the migration.
	BeforeEachUp []Hook
	// AfterEachUp runs inside each Up step transaction/connection after the migration succeeds and before history insert/commit.
	AfterEachUp []Hook
	// AfterEachUpError runs on a fresh connection after a failed Up step rolls back (skipped if BeforeEachUp failed).
	AfterEachUpError []Hook
	// BeforeDown runs once before the first planned Down migration, outside any migration transaction.
	BeforeDown []Hook
	// AfterDown runs once after all planned Down migrations commit, outside any migration transaction.
	AfterDown []Hook
	// AfterDownError runs after a Down step fails or is canceled once BeforeDown has succeeded.
	AfterDownError []Hook
	// BeforeEachDown runs inside each Down step transaction/connection before executing the rollback.
	BeforeEachDown []Hook
	// AfterEachDown runs inside each Down step transaction/connection after the rollback succeeds and before history delete/commit.
	AfterEachDown []Hook
	// AfterEachDownError runs on a fresh connection after a failed Down step rolls back (skipped if BeforeEachDown failed).
	AfterEachDownError []Hook
}

func (h Hooks) clone() Hooks {
	return Hooks{
		BeforeUp:           append([]Hook(nil), h.BeforeUp...),
		AfterUp:            append([]Hook(nil), h.AfterUp...),
		AfterUpError:       append([]Hook(nil), h.AfterUpError...),
		BeforeEachUp:       append([]Hook(nil), h.BeforeEachUp...),
		AfterEachUp:        append([]Hook(nil), h.AfterEachUp...),
		AfterEachUpError:   append([]Hook(nil), h.AfterEachUpError...),
		BeforeDown:         append([]Hook(nil), h.BeforeDown...),
		AfterDown:          append([]Hook(nil), h.AfterDown...),
		AfterDownError:     append([]Hook(nil), h.AfterDownError...),
		BeforeEachDown:     append([]Hook(nil), h.BeforeEachDown...),
		AfterEachDown:      append([]Hook(nil), h.AfterEachDown...),
		AfterEachDownError: append([]Hook(nil), h.AfterEachDownError...),
	}
}

func (h Hooks) forPhase(phase HookPhase) ([]Hook, error) {
	switch phase {
	case HookBeforeUp:
		return h.BeforeUp, nil
	case HookAfterUp:
		return h.AfterUp, nil
	case HookAfterUpError:
		return h.AfterUpError, nil
	case HookBeforeEachUp:
		return h.BeforeEachUp, nil
	case HookAfterEachUp:
		return h.AfterEachUp, nil
	case HookAfterEachUpError:
		return h.AfterEachUpError, nil
	case HookBeforeDown:
		return h.BeforeDown, nil
	case HookAfterDown:
		return h.AfterDown, nil
	case HookAfterDownError:
		return h.AfterDownError, nil
	case HookBeforeEachDown:
		return h.BeforeEachDown, nil
	case HookAfterEachDown:
		return h.AfterEachDown, nil
	case HookAfterEachDownError:
		return h.AfterEachDownError, nil
	default:
		return nil, fmt.Errorf("unknown hook phase: %q", phase)
	}
}

var allHookPhases = []HookPhase{
	HookBeforeUp,
	HookBeforeEachUp,
	HookAfterEachUp,
	HookAfterEachUpError,
	HookAfterUp,
	HookAfterUpError,
	HookBeforeDown,
	HookBeforeEachDown,
	HookAfterEachDown,
	HookAfterEachDownError,
	HookAfterDown,
	HookAfterDownError,
}

func validateHooks(h Hooks) error {
	for _, phase := range allHookPhases {
		hooks, err := h.forPhase(phase)
		if err != nil {
			return err
		}
		for idx, hook := range hooks {
			if hook.Run == nil {
				return fmt.Errorf("hook %s[%d]: run callback is required", phase, idx)
			}
		}
	}
	return nil
}

func directionHookPhases(direction Direction) []HookPhase {
	if direction == DirectionDown {
		return []HookPhase{
			HookBeforeDown,
			HookBeforeEachDown,
			HookAfterEachDown,
			HookAfterEachDownError,
			HookAfterDown,
			HookAfterDownError,
		}
	}
	return []HookPhase{
		HookBeforeUp,
		HookBeforeEachUp,
		HookAfterEachUp,
		HookAfterEachUpError,
		HookAfterUp,
		HookAfterUpError,
	}
}

func (s *Service) prepareHooks(direction Direction) error {
	for _, phase := range directionHookPhases(direction) {
		hooks, err := s.cfg.Hooks.forPhase(phase)
		if err != nil {
			return err
		}
		for _, hook := range hooks {
			if hook.Prepare == nil {
				continue
			}
			if err := s.runHookPrepare(phase, hook); err != nil {
				return err
			}
		}
	}
	return nil
}

type hookError struct {
	msg   string
	cause error
}

func (e *hookError) Error() string {
	return e.msg
}

func (e *hookError) Unwrap() error {
	return e.cause
}

func wrapHookError(prefix string, phase HookPhase, hook Hook, cause error) error {
	label := formatHookLabel(phase, hook)
	if prefix != "" {
		label = prefix + " " + label
	}
	reason := "hook failed"
	switch {
	case errors.Is(cause, context.Canceled):
		reason = "canceled"
	case errors.Is(cause, context.DeadlineExceeded):
		reason = "timed out"
	}
	return &hookError{
		msg:   fmt.Sprintf("%s: %s", label, reason),
		cause: cause,
	}
}

func (s *Service) runHookPrepare(phase HookPhase, hook Hook) (err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("prepare %s: hook panicked", formatHookLabel(phase, hook))
		}
	}()
	if err = hook.Prepare(s.ctx, s.cfg.DryRun); err != nil {
		return wrapHookError("prepare", phase, hook, err)
	}
	return nil
}

func (s *Service) writeDryRunPlan(direction Direction, plan []plannedMigration) error {
	beforeRun := HookBeforeUp
	beforeEach := HookBeforeEachUp
	afterEach := HookAfterEachUp
	afterRun := HookAfterUp
	if direction == DirectionDown {
		beforeRun = HookBeforeDown
		beforeEach = HookBeforeEachDown
		afterEach = HookAfterEachDown
		afterRun = HookAfterDown
	}

	if err := s.writeDryRunPhase(beforeRun); err != nil {
		return err
	}
	for _, item := range plan {
		if err := s.writeDryRunPhase(beforeEach); err != nil {
			return err
		}
		if err := item.step.WritePlan(s.cfg.DryRunOutput); err != nil {
			return err
		}
		if err := s.writeDryRunPhase(afterEach); err != nil {
			return err
		}
	}
	return s.writeDryRunPhase(afterRun)
}

func (s *Service) writeDryRunPhase(phase HookPhase) error {
	hooks, err := s.cfg.Hooks.forPhase(phase)
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		line := formatDryRunHookLine(phase, hook)
		if _, err := io.WriteString(s.cfg.DryRunOutput, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}

func formatDryRunHookLine(phase HookPhase, hook Hook) string {
	name := sanitizeHookText(hook.Name)
	desc := sanitizeHookText(hook.Description)
	switch {
	case name != "" && desc != "":
		return fmt.Sprintf("-- hook %s: %s (%s) (not executed)", phase, name, desc)
	case name != "":
		return fmt.Sprintf("-- hook %s: %s (not executed)", phase, name)
	case desc != "":
		return fmt.Sprintf("-- hook %s (%s) (not executed)", phase, desc)
	default:
		return fmt.Sprintf("-- hook %s (not executed)", phase)
	}
}

func formatHookLabel(phase HookPhase, hook Hook) string {
	name := sanitizeHookText(hook.Name)
	if name == "" {
		return fmt.Sprintf("hook %s", phase)
	}
	return fmt.Sprintf("hook %s (%s)", phase, name)
}

// Match an absolute path start at a word boundary, including Windows paths
// on non-Windows hosts. Suppress the field to cover paths containing spaces.
var absoluteHookPath = regexp.MustCompile(`(^|[^\pL\pN_./\\-])([/\\]|[A-Za-z]:[/\\])`)

func sanitizeHookText(raw string) string {
	cleaned := strings.NewReplacer("\r", " ", "\n", " ").Replace(raw)
	if absoluteHookPath.MatchString(cleaned) {
		return "[redacted]"
	}
	return strings.TrimSpace(cleaned)
}

func (s *Service) runNormalHooks(
	ctx context.Context,
	phase HookPhase,
	direction Direction,
	sharedDB DBExecutor,
	planned []Migration,
	applied []Migration,
	current *Migration,
) error {
	hooks, err := s.cfg.Hooks.forPhase(phase)
	if err != nil {
		return err
	}
	if len(hooks) == 0 {
		return nil
	}
	for _, hook := range hooks {
		if err := ctx.Err(); err != nil {
			return wrapHookError("", phase, hook, err)
		}
		if err := s.invokeHook(ctx, phase, direction, hook, sharedDB, planned, applied, current, nil, false); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return wrapHookError("", phase, hook, err)
		}
	}
	return nil
}

func (s *Service) runErrorHooks(
	phase HookPhase,
	direction Direction,
	planned []Migration,
	applied []Migration,
	current *Migration,
	cause error,
) error {
	hooks, err := s.cfg.Hooks.forPhase(phase)
	if err != nil {
		return err
	}
	if len(hooks) == 0 {
		return nil
	}
	canceled := s.ctx.Err() != nil || errors.Is(cause, context.Canceled)
	timeout := s.cfg.ErrorHookTimeout
	if timeout <= 0 {
		timeout = DefaultErrorHookTimeout
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), timeout)
	defer cancel()

	var combined error
	for _, hook := range hooks {
		if err := s.invokeHook(hookCtx, phase, direction, hook, nil, planned, applied, current, cause, canceled); err != nil {
			combined = errors.Join(combined, err)
		}
	}
	return combined
}

func (s *Service) invokeHook(
	ctx context.Context,
	phase HookPhase,
	direction Direction,
	hook Hook,
	sharedDB DBExecutor,
	planned []Migration,
	applied []Migration,
	current *Migration,
	cause error,
	canceled bool,
) (err error) {
	executor := &hookExecutor{
		db:     s.cfg.DB,
		shared: sharedDB,
		ctx:    ctx,
	}
	defer func() {
		if recover() != nil {
			err = errors.Join(err, fmt.Errorf("%s: hook panicked", formatHookLabel(phase, hook)))
		}
		if closeErr := executor.close(err != nil); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		if ctxErr := ctx.Err(); err == nil && ctxErr != nil {
			err = wrapHookError("", phase, hook, ctxErr)
		}
	}()

	event := HookEvent{
		Phase:      phase,
		Direction:  direction,
		Dialect:    s.cfg.Dialect.Name(),
		SchemaName: s.cfg.SchemaName,
		DataSource: s.cfg.DataSourceName,
		DB:         executor,
		Planned:    cloneMigrations(planned),
		Applied:    cloneMigrations(applied),
		Migration:  cloneMigrationPtr(current),
		Err:        cause,
		Canceled:   canceled,
	}
	if err = hook.Run(ctx, event); err != nil {
		return wrapHookError("", phase, hook, err)
	}
	return nil
}

var errHookExecutorClosed = errors.New("hook database executor is closed")

// hookExecutor scopes query rows to one callback. If the step supplies no
// runner, the first database call acquires a dedicated connection.
type hookExecutor struct {
	mu     sync.Mutex
	db     *sql.DB
	shared DBExecutor
	ctx    context.Context
	conn   *sql.Conn
	rows   []*sql.Rows
	closed bool
}

func (e *hookExecutor) acquire(ctx context.Context) (DBExecutor, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errHookExecutorClosed
	}
	if e.shared != nil {
		return e.shared, nil
	}
	if e.conn != nil {
		return e.conn, nil
	}
	if ctx == nil {
		ctx = e.ctx
	}
	conn, err := e.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	e.conn = conn
	return conn, nil
}

func (e *hookExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	runner, err := e.acquire(ctx)
	if err != nil {
		return nil, err
	}
	return runner.ExecContext(ctx, query, args...)
}

func (e *hookExecutor) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	runner, err := e.acquire(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := runner.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		_ = rows.Close()
		return nil, errHookExecutorClosed
	}
	e.rows = append(e.rows, rows)
	e.mu.Unlock()
	return rows, nil
}

func (e *hookExecutor) close(discard bool) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	conn := e.conn
	rows := e.rows
	e.conn = nil
	e.rows = nil
	e.mu.Unlock()

	var err error
	for _, result := range rows {
		if closeErr := result.Close(); closeErr != nil {
			err = errors.Join(err, &hookError{
				msg:   "close hook query rows failed",
				cause: closeErr,
			})
		}
	}
	if conn == nil {
		return err
	}
	if discard || err != nil || e.ctx.Err() != nil {
		discardErr := conn.Raw(func(any) error { return driver.ErrBadConn })
		if discardErr != nil && !errors.Is(discardErr, driver.ErrBadConn) && !errors.Is(discardErr, sql.ErrConnDone) {
			err = errors.Join(err, errors.New("discard hook connection failed"))
		}
	}
	if closeErr := conn.Close(); closeErr != nil && !errors.Is(closeErr, sql.ErrConnDone) {
		err = errors.Join(err, errors.New("close hook connection failed"))
	}
	return err
}

func cloneMigration(m Migration) Migration {
	return Migration{
		Filename:       m.Filename,
		Source:         m.Source,
		Version:        m.Version,
		Hash:           m.Hash,
		UpStatements:   append([]string(nil), m.UpStatements...),
		DownStatements: append([]string(nil), m.DownStatements...),
	}
}

func cloneMigrationPtr(m *Migration) *Migration {
	if m == nil {
		return nil
	}
	copied := cloneMigration(*m)
	return &copied
}

func cloneMigrations(items []Migration) []Migration {
	if len(items) == 0 {
		return nil
	}
	out := make([]Migration, len(items))
	for i, m := range items {
		out[i] = cloneMigration(m)
	}
	return out
}

func migrationsFromPlan(plan []plannedMigration) []Migration {
	out := make([]Migration, len(plan))
	for i, item := range plan {
		out[i] = item.migration
	}
	return out
}
