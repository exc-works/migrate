package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/exc-works/migrate/internal/config"
	"github.com/exc-works/migrate/internal/logger"
	"github.com/exc-works/migrate/internal/migrate"
	"github.com/exc-works/migrate/internal/parser"
	"github.com/exc-works/migrate/internal/script"
	"github.com/exc-works/migrate/internal/source"
)

const (
	defaultCommandWaitDelay = 2 * time.Second
	maxHookLogLineBytes     = 4096
)

func buildCLIHooks(cfg *config.HooksConfig, dialectName string, scriptOpts script.Options, log logger.Logger) migrate.Hooks {
	if cfg == nil {
		return migrate.Hooks{}
	}
	if log == nil {
		log = logger.NoopLogger{}
	}
	convert := func(phase migrate.HookPhase, items []config.HookConfig) []migrate.Hook {
		if len(items) == 0 {
			return nil
		}
		out := make([]migrate.Hook, 0, len(items))
		for _, item := range items {
			out = append(out, buildCLIHook(phase, item, dialectName, scriptOpts, log))
		}
		return out
	}
	return migrate.Hooks{
		BeforeUp:           convert(migrate.HookBeforeUp, cfg.BeforeUp),
		BeforeEachUp:       convert(migrate.HookBeforeEachUp, cfg.BeforeEachUp),
		AfterEachUp:        convert(migrate.HookAfterEachUp, cfg.AfterEachUp),
		AfterEachUpError:   convert(migrate.HookAfterEachUpError, cfg.AfterEachUpError),
		AfterUp:            convert(migrate.HookAfterUp, cfg.AfterUp),
		AfterUpError:       convert(migrate.HookAfterUpError, cfg.AfterUpError),
		BeforeDown:         convert(migrate.HookBeforeDown, cfg.BeforeDown),
		BeforeEachDown:     convert(migrate.HookBeforeEachDown, cfg.BeforeEachDown),
		AfterEachDown:      convert(migrate.HookAfterEachDown, cfg.AfterEachDown),
		AfterEachDownError: convert(migrate.HookAfterEachDownError, cfg.AfterEachDownError),
		AfterDown:          convert(migrate.HookAfterDown, cfg.AfterDown),
		AfterDownError:     convert(migrate.HookAfterDownError, cfg.AfterDownError),
	}
}

func buildCLIHook(phase migrate.HookPhase, item config.HookConfig, dialectName string, scriptOpts script.Options, log logger.Logger) migrate.Hook {
	switch item.Kind() {
	case config.HookKindSQL:
		return buildSQLHook(item)
	case config.HookKindScript:
		return buildScriptHook(item, dialectName, scriptOpts)
	default:
		return buildCommandHook(phase, item, log)
	}
}

func buildSQLHook(item config.HookConfig) migrate.Hook {
	var mu sync.Mutex
	var statements []string

	return migrate.Hook{
		Name:        item.Name,
		Description: "sql: " + item.SQL,
		Prepare: func(ctx context.Context, dryRun bool) error {
			content, err := os.ReadFile(item.ResolvedPath)
			if err != nil {
				return errors.New("cannot read hook SQL file")
			}
			parsed, err := parser.SplitHookSQLStatements(bytes.NewReader(content))
			if err != nil {
				return errors.New("invalid hook SQL file")
			}
			if len(parsed) == 0 {
				return errors.New("hook SQL file contains no statements")
			}
			mu.Lock()
			statements = parsed
			mu.Unlock()
			return nil
		},
		Run: func(ctx context.Context, event migrate.HookEvent) error {
			mu.Lock()
			stmts := append([]string(nil), statements...)
			mu.Unlock()
			if len(stmts) == 0 {
				return errors.New("hook SQL statements were not prepared")
			}
			runCtx := ctx
			var cancel context.CancelFunc
			if item.ParsedTimeout > 0 {
				runCtx, cancel = context.WithTimeout(ctx, item.ParsedTimeout)
				defer cancel()
			}
			for _, stmt := range stmts {
				if _, err := event.DB.ExecContext(runCtx, stmt); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func buildScriptHook(item config.HookConfig, dialectName string, scriptOpts script.Options) migrate.Hook {
	var mu sync.Mutex
	var program *script.HookProgram

	return migrate.Hook{
		Name:        item.Name,
		Description: "script: " + item.Script,
		Prepare: func(ctx context.Context, dryRun bool) error {
			if !script.SupportedDialect(dialectName) {
				return errors.New("script hook dialect is unsupported")
			}
			content, err := os.ReadFile(item.ResolvedPath)
			if err != nil {
				return errors.New("cannot read hook script file")
			}
			absDir, err := filepath.Abs(filepath.Dir(item.ResolvedPath))
			if err != nil {
				return errors.New("cannot resolve hook script directory")
			}
			baseName := filepath.Base(item.ResolvedPath)
			opts := scriptOpts
			if item.ParsedTimeout > 0 {
				opts.Timeout = item.ParsedTimeout
			}
			compiled, err := script.CompileHook(baseName, string(content), opts, &source.ModuleContext{
				Directory: absDir,
				EntryPath: baseName,
			})
			if err != nil {
				return err
			}
			if !dryRun {
				if err := compiled.ValidateExports(ctx); err != nil {
					return err
				}
			}
			mu.Lock()
			program = compiled
			mu.Unlock()
			return nil
		},
		Run: func(ctx context.Context, event migrate.HookEvent) error {
			mu.Lock()
			compiled := program
			mu.Unlock()
			if compiled == nil {
				return errors.New("hook script was not prepared")
			}
			runCtx := ctx
			var cancel context.CancelFunc
			if item.ParsedTimeout > 0 {
				runCtx, cancel = context.WithTimeout(ctx, item.ParsedTimeout)
				defer cancel()
			}
			return compiled.Execute(runCtx, event.DB, event.Dialect, buildHookScriptEvent(event))
		},
	}
}

func buildCommandHook(phase migrate.HookPhase, item config.HookConfig, log logger.Logger) migrate.Hook {
	label := string(phase)
	if strings.TrimSpace(item.Name) != "" {
		label = label + ":" + strings.TrimSpace(item.Name)
	}
	return migrate.Hook{
		Name:        item.Name,
		Description: config.HookKindCommand,
		Prepare: func(ctx context.Context, dryRun bool) error {
			if len(item.Command) == 0 || strings.TrimSpace(item.Command[0]) == "" {
				return errors.New("hook command executable is required")
			}
			info, err := os.Stat(item.ResolvedWorkingDir)
			if err != nil || !info.IsDir() {
				return errors.New("hook command working directory is unavailable")
			}
			return nil
		},
		Run: func(ctx context.Context, event migrate.HookEvent) error {
			runCtx := ctx
			var cancel context.CancelFunc
			if item.ParsedTimeout > 0 {
				runCtx, cancel = context.WithTimeout(ctx, item.ParsedTimeout)
				defer cancel()
			}

			exe := item.Command[0]
			if !filepath.IsAbs(exe) && filepath.Base(exe) != exe {
				exe = filepath.Join(item.ResolvedWorkingDir, exe)
			}
			cmd := exec.CommandContext(runCtx, exe, item.Command[1:]...)
			cmd.Dir = item.ResolvedWorkingDir
			cmd.Env = mergeHookEnv(os.Environ(), buildHookCommandEnv(event))

			stdoutWriter := &hookLogWriter{
				logFn: func(line string) {
					log.Infof("[hook=%q] %s", label, line)
				},
			}
			stderrWriter := &hookLogWriter{
				logFn: func(line string) {
					log.Warnf("[hook=%q] %s", label, line)
				},
			}
			cmd.Stdout = stdoutWriter
			cmd.Stderr = stderrWriter

			cleanupProcess := configureHookCommandProcess(cmd, defaultCommandWaitDelay)
			err := cmd.Run()
			if cleanupProcess != nil && err != nil {
				cleanupProcess()
			}
			stdoutWriter.Flush()
			stderrWriter.Flush()

			if err != nil {
				if runCtx.Err() != nil {
					return runCtx.Err()
				}
				return errors.New("hook command execution failed")
			}
			return nil
		},
	}
}

func buildHookScriptEvent(event migrate.HookEvent) script.HookScriptEvent {
	var version, filename string
	if event.Migration != nil {
		version = event.Migration.Version
		filename = event.Migration.Filename
	}
	return script.HookScriptEvent{
		Phase:      string(event.Phase),
		Direction:  event.Direction.String(),
		Dialect:    event.Dialect,
		SchemaName: event.SchemaName,
		DataSource: event.DataSource,
		Version:    version,
		Filename:   filename,
		Canceled:   event.Canceled,
		Error:      sanitizeHookCause(event),
	}
}

func buildHookCommandEnv(event migrate.HookEvent) map[string]string {
	var version, filename string
	if event.Migration != nil {
		version = event.Migration.Version
		filename = event.Migration.Filename
	}
	return map[string]string{
		"MIGRATE_HOOK":          string(event.Phase),
		"MIGRATE_DIRECTION":     event.Direction.String(),
		"MIGRATE_DIALECT":       event.Dialect,
		"MIGRATE_SCHEMA":        event.SchemaName,
		"MIGRATE_DATA_SOURCE":   event.DataSource,
		"MIGRATE_VERSION":       version,
		"MIGRATE_FILENAME":      filename,
		"MIGRATE_PLANNED_COUNT": strconv.Itoa(len(event.Planned)),
		"MIGRATE_APPLIED_COUNT": strconv.Itoa(len(event.Applied)),
		"MIGRATE_CANCELED":      strconv.FormatBool(event.Canceled),
		"MIGRATE_ERROR":         sanitizeHookCause(event),
	}
}

func mergeHookEnv(base []string, overlay map[string]string) []string {
	out := make([]string, 0, len(base)+len(overlay))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			lookup := key
			if runtime.GOOS == "windows" {
				lookup = strings.ToUpper(key)
			}
			if _, replaced := overlay[lookup]; replaced {
				continue
			}
		}
		out = append(out, entry)
	}
	for _, key := range []string{
		"MIGRATE_HOOK",
		"MIGRATE_DIRECTION",
		"MIGRATE_DIALECT",
		"MIGRATE_SCHEMA",
		"MIGRATE_DATA_SOURCE",
		"MIGRATE_VERSION",
		"MIGRATE_FILENAME",
		"MIGRATE_PLANNED_COUNT",
		"MIGRATE_APPLIED_COUNT",
		"MIGRATE_CANCELED",
		"MIGRATE_ERROR",
	} {
		out = append(out, fmt.Sprintf("%s=%s", key, overlay[key]))
	}
	return out
}

func sanitizeHookCause(event migrate.HookEvent) string {
	if event.Err == nil {
		return ""
	}
	if event.Canceled || errors.Is(event.Err, context.Canceled) {
		return "migration canceled"
	}
	if errors.Is(event.Err, context.DeadlineExceeded) {
		return "migration timed out"
	}
	if event.Migration != nil && event.Migration.Filename != "" {
		return fmt.Sprintf("%s migration %s failed", event.Direction.String(), event.Migration.Filename)
	}
	return fmt.Sprintf("%s migration failed", event.Direction.String())
}

type hookLogWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	logFn func(string)
}

func (w *hookLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	total := len(p)
	for len(p) > 0 {
		idx := bytes.IndexByte(p, '\n')
		if idx < 0 {
			w.writeChunkLocked(p)
			break
		}
		w.writeChunkLocked(p[:idx])
		w.emitLocked()
		p = p[idx+1:]
	}
	return total, nil
}

func (w *hookLogWriter) writeChunkLocked(chunk []byte) {
	remaining := maxHookLogLineBytes - w.buf.Len()
	if remaining <= 0 {
		return
	}
	if len(chunk) > remaining {
		chunk = chunk[:remaining]
	}
	_, _ = w.buf.Write(chunk)
}

func (w *hookLogWriter) emitLocked() {
	line := strings.TrimRight(w.buf.String(), "\r")
	w.buf.Reset()
	if line != "" && w.logFn != nil {
		w.logFn(line)
	}
}

func (w *hookLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.Len() > 0 {
		w.emitLocked()
	}
}
