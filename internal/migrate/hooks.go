package migrate

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/exc-works/migrate/internal/parser"
)

const DefaultErrorHookTimeout = 30 * time.Second

type HookPhase string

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

// DBExecutor abstracts *sql.Tx, *sql.Conn, *sql.DB, and the lazy per-hook
// connection wrapper used by run-level and error hooks.
type DBExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type HookEvent struct {
	Phase      HookPhase
	Direction  string
	Dialect    string
	SchemaName string
	DataSource string
	DB         DBExecutor
	Planned    []Migration
	Applied    []Migration
	Migration  *Migration
	Err        error
	Canceled   bool
}

type HookFunc func(ctx context.Context, event HookEvent) error

type Hook struct {
	Name        string
	Description string
	Prepare     func(ctx context.Context, dryRun bool) error
	Run         HookFunc
}

type Hooks struct {
	BeforeUp           []Hook
	AfterUp            []Hook
	AfterUpError       []Hook
	BeforeEachUp       []Hook
	AfterEachUp        []Hook
	AfterEachUpError   []Hook
	BeforeDown         []Hook
	AfterDown          []Hook
	AfterDownError     []Hook
	BeforeEachDown     []Hook
	AfterEachDown      []Hook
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

func (h Hooks) forPhase(phase HookPhase) []Hook {
	switch phase {
	case HookBeforeUp:
		return h.BeforeUp
	case HookAfterUp:
		return h.AfterUp
	case HookAfterUpError:
		return h.AfterUpError
	case HookBeforeEachUp:
		return h.BeforeEachUp
	case HookAfterEachUp:
		return h.AfterEachUp
	case HookAfterEachUpError:
		return h.AfterEachUpError
	case HookBeforeDown:
		return h.BeforeDown
	case HookAfterDown:
		return h.AfterDown
	case HookAfterDownError:
		return h.AfterDownError
	case HookBeforeEachDown:
		return h.BeforeEachDown
	case HookAfterEachDown:
		return h.AfterEachDown
	case HookAfterEachDownError:
		return h.AfterEachDownError
	default:
		return nil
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
		for idx, hook := range h.forPhase(phase) {
			if hook.Run == nil {
				return fmt.Errorf("hook %s[%d]: run callback is required", phase, idx)
			}
		}
	}
	return nil
}

func directionHookPhases(direction string) []HookPhase {
	if direction == parser.DirectionDownName {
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

func (s *Service) prepareHooks(direction string) error {
	for _, phase := range directionHookPhases(direction) {
		for _, hook := range s.cfg.Hooks.forPhase(phase) {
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

func (s *Service) writeDryRunPlan(direction string, plan []plannedMigration) error {
	beforeRun := HookBeforeUp
	beforeEach := HookBeforeEachUp
	afterEach := HookAfterEachUp
	afterRun := HookAfterUp
	if direction == parser.DirectionDownName {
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
	for _, hook := range s.cfg.Hooks.forPhase(phase) {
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

func sanitizeHookText(raw string) string {
	cleaned := strings.NewReplacer("\r", " ", "\n", " ").Replace(raw)
	return strings.TrimSpace(cleaned)
}

func (s *Service) runNormalHooks(
	ctx context.Context,
	phase HookPhase,
	direction string,
	sharedDB DBExecutor,
	planned []Migration,
	applied []Migration,
	current *Migration,
) error {
	hooks := s.cfg.Hooks.forPhase(phase)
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
	direction string,
	planned []Migration,
	applied []Migration,
	current *Migration,
	cause error,
) error {
	hooks := s.cfg.Hooks.forPhase(phase)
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
	direction string,
	hook Hook,
	sharedDB DBExecutor,
	planned []Migration,
	applied []Migration,
	current *Migration,
	cause error,
	canceled bool,
) (err error) {
	dbExec := sharedDB
	var lazy *lazyConnExecutor
	if dbExec == nil {
		lazy = &lazyConnExecutor{
			db:         s.cfg.DB,
			defaultCtx: ctx,
		}
		dbExec = lazy
	}

	var failed bool
	defer func() {
		if recover() != nil {
			failed = true
			err = errors.Join(err, fmt.Errorf("%s: hook panicked", formatHookLabel(phase, hook)))
		}
		if lazy != nil {
			if closeErr := lazy.close(failed || err != nil); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}
	}()

	event := HookEvent{
		Phase:      phase,
		Direction:  direction,
		Dialect:    s.cfg.Dialect.Name(),
		SchemaName: s.cfg.SchemaName,
		DataSource: s.cfg.DataSourceName,
		DB:         dbExec,
		Planned:    cloneMigrations(planned),
		Applied:    cloneMigrations(applied),
		Migration:  cloneMigrationPtr(current),
		Err:        cause,
		Canceled:   canceled,
	}
	if err = hook.Run(ctx, event); err != nil {
		failed = true
		return wrapHookError("", phase, hook, err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		failed = true
		return wrapHookError("", phase, hook, ctxErr)
	}
	return nil
}

// lazyConnExecutor acquires a dedicated *sql.Conn on first DB call so
// database-independent hooks never dial the database.
type lazyConnExecutor struct {
	mu         sync.Mutex
	db         *sql.DB
	defaultCtx context.Context
	conn       *sql.Conn
	closed     bool
}

func (e *lazyConnExecutor) acquire(ctx context.Context) (*sql.Conn, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("hook database executor is closed")
	}
	if e.conn != nil {
		return e.conn, nil
	}
	if ctx == nil {
		ctx = e.defaultCtx
	}
	conn, err := e.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	e.conn = conn
	return conn, nil
}

func (e *lazyConnExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	conn, err := e.acquire(ctx)
	if err != nil {
		return nil, err
	}
	return conn.ExecContext(ctx, query, args...)
}

func (e *lazyConnExecutor) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	conn, err := e.acquire(ctx)
	if err != nil {
		return nil, err
	}
	return conn.QueryContext(ctx, query, args...)
}

func (e *lazyConnExecutor) close(discard bool) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	conn := e.conn
	e.conn = nil
	e.mu.Unlock()

	if conn == nil {
		return nil
	}
	var err error
	if discard {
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
