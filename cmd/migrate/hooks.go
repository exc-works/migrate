package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/exc-works/migrate/internal/config"
	"github.com/exc-works/migrate/internal/logger"
	"github.com/exc-works/migrate/internal/migrate"
	"github.com/exc-works/migrate/internal/parser"
	"github.com/exc-works/migrate/internal/process"
	"github.com/exc-works/migrate/internal/script"
	"github.com/exc-works/migrate/internal/source"
)

const (
	defaultCommandWaitDelay = 2 * time.Second
	maxHookLogLineBytes     = 4096
	pemBlockBegin           = "-----BEGIN "
	privateKeyHeaderSuffix  = "PRIVATE KEY-----"
)

func buildCLIHooks(cfg *config.HooksConfig, dialectName string, scriptOpts script.Options, log logger.Logger, knownSecrets []string) migrate.Hooks {
	if cfg == nil {
		return migrate.Hooks{}
	}
	if log == nil {
		log = logger.NoopLogger{}
	}
	redactor := newHookOutputRedactor(knownSecrets)
	convert := func(phase migrate.HookPhase, items []config.HookConfig) []migrate.Hook {
		if len(items) == 0 {
			return nil
		}
		out := make([]migrate.Hook, 0, len(items))
		for _, item := range items {
			out = append(out, buildCLIHook(phase, item, dialectName, scriptOpts, log, redactor))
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

func buildCLIHook(phase migrate.HookPhase, item config.HookConfig, dialectName string, scriptOpts script.Options, log logger.Logger, redactor *hookOutputRedactor) migrate.Hook {
	item.Name = redactor.sanitizeLine(migrate.SanitizeHookText(item.Name))
	switch item.Kind() {
	case config.HookKindSQL:
		return buildSQLHook(item)
	case config.HookKindScript:
		return buildScriptHook(item, dialectName, scriptOpts)
	case config.HookKindCommand:
		return buildCommandHook(phase, item, log, redactor)
	default:
		panic("unsupported CLI hook execution kind")
	}
}

func buildSQLHook(item config.HookConfig) migrate.Hook {
	var mu sync.Mutex
	var statements []string

	return migrate.Hook{
		Name:        item.Name,
		Description: "sql: " + safeHookDisplayPath(item.SQL),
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
	var program *script.Program

	return migrate.Hook{
		Name:        item.Name,
		Description: "script: " + safeHookDisplayPath(item.Script),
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
				if _, err := compiled.Instantiate(ctx); err != nil {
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
			invocation, err := compiled.Instantiate(runCtx)
			if err != nil {
				return err
			}
			return invocation.ExecuteHook(runCtx, event.DB, event.Dialect, buildHookScriptEvent(event))
		},
	}
}

func buildCommandHook(phase migrate.HookPhase, item config.HookConfig, log logger.Logger, redactor *hookOutputRedactor) migrate.Hook {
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
				redactor: redactor,
				logFn: func(line string) {
					log.Infof("[hook=%q] %s", label, line)
				},
			}
			stderrWriter := &hookLogWriter{
				redactor: redactor,
				logFn: func(line string) {
					log.Warnf("[hook=%q] %s", label, line)
				},
			}
			cmd.Stdout = stdoutWriter
			cmd.Stderr = stderrWriter

			cleanupProcess := process.Configure(cmd, defaultCommandWaitDelay)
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

func safeHookDisplayPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "~") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return filepath.Base(trimmed)
	}
	return filepath.ToSlash(filepath.Clean(trimmed))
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

var (
	urlCredentialPattern  = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]+:)([^/\s@]+)(@)`)
	kvCredentialPattern   = regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd|secret|token|passphrase|api[_-]?key|access[_-]?key|auth[_-]?token)\b\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;'"&]+)`)
	bearerTokenPattern    = regexp.MustCompile(`(?i)(\b(?:authorization\s*:\s*)?bearer\s+)([^\s,;'"&]+)`)
	secretEnvKeyPattern   = regexp.MustCompile(`(?i)(?:password|passwd|pwd|secret|token|passphrase|private[_-]?key|api[_-]?key|access[_-]?key|dsn)`)
	privateKeyBeginRegexp = regexp.MustCompile(pemBlockBegin + `[A-Z0-9 ]*` + privateKeyHeaderSuffix)
	privateKeyEndRegexp   = regexp.MustCompile(`-----END [A-Z0-9 ]*` + privateKeyHeaderSuffix)
)

// hookOutputRedactor removes known secret values and credential patterns from command output.
type hookOutputRedactor struct {
	literals []string
}

func newHookOutputRedactor(knownSecrets []string) *hookOutputRedactor {
	seen := make(map[string]struct{}, len(knownSecrets))
	literals := make([]string, 0, len(knownSecrets))
	for _, s := range knownSecrets {
		if len(s) < 4 {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		literals = append(literals, s)
	}
	// Replace longest literals first so full DSNs are redacted before substrings.
	sort.Slice(literals, func(i, j int) bool {
		return len(literals[i]) > len(literals[j])
	})
	return &hookOutputRedactor{
		literals: literals,
	}
}

func (r *hookOutputRedactor) sanitizeLine(line string) string {
	out := stripControlChars(line)
	if r != nil {
		for _, lit := range r.literals {
			out = strings.ReplaceAll(out, lit, "[REDACTED]")
		}
	}
	out = urlCredentialPattern.ReplaceAllString(out, "${1}[REDACTED]${3}")
	out = kvCredentialPattern.ReplaceAllString(out, "${1}[REDACTED]")
	out = bearerTokenPattern.ReplaceAllString(out, "${1}[REDACTED]")
	return out
}

func stripControlChars(in string) string {
	var b strings.Builder
	b.Grow(len(in))
	for _, r := range in {
		if r == '\t' || (r >= 0x20 && r != 0x7f) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func collectHookRedactionSecrets(c *config.FileConfig) []string {
	if c == nil {
		return nil
	}
	secrets := make([]string, 0, 4)
	if c.DataSourceName != "" {
		secrets = append(secrets, c.DataSourceName)
	}
	if c.SSHTunnel != nil {
		for _, envName := range []string{
			c.SSHTunnel.Auth.PasswordEnv,
			c.SSHTunnel.Auth.PassphraseEnv,
		} {
			if envName != "" {
				if val := os.Getenv(envName); val != "" {
					secrets = append(secrets, val)
				}
			}
		}
		if c.SSHTunnel.Proxy != nil && c.SSHTunnel.Proxy.PasswordEnv != "" {
			if val := os.Getenv(c.SSHTunnel.Proxy.PasswordEnv); val != "" {
				secrets = append(secrets, val)
			}
		}
	}
	for _, entry := range os.Environ() {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || len(val) < 6 {
			continue
		}
		if secretEnvKeyPattern.MatchString(key) {
			secrets = append(secrets, val)
		}
	}
	return secrets
}

// hookLogWriter buffers one command output stream by line and redacts it before logging.
// It limits the bytes buffered per line and tracks private key blocks across lines.
type hookLogWriter struct {
	mu                  sync.Mutex
	buf                 bytes.Buffer
	redactor            *hookOutputRedactor
	inPrivateKey        bool
	oversizedLine       bool
	markerTail          []byte
	sawPEMBegin         bool
	sawPrivateKeySuffix bool
	logFn               func(string)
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
	if w.oversizedLine {
		w.inspectOversizedLine(chunk)
		return
	}
	if len(chunk) <= maxHookLogLineBytes-w.buf.Len() {
		_, _ = w.buf.Write(chunk)
		return
	}
	w.oversizedLine = true
	w.inspectOversizedLine(w.buf.Bytes())
	w.inspectOversizedLine(chunk)
	w.buf.Reset()
}

func (w *hookLogWriter) inspectOversizedLine(chunk []byte) {
	if w.sawPEMBegin && w.sawPrivateKeySuffix {
		return
	}
	// Keep only enough bytes to recognize markers split across Write calls.
	const tailSize = max(len(pemBlockBegin), len(privateKeyHeaderSuffix)) - 1
	boundary := append(w.markerTail, chunk[:min(len(chunk), tailSize)]...)
	w.sawPEMBegin = w.sawPEMBegin || bytes.Contains(boundary, []byte(pemBlockBegin)) || bytes.Contains(chunk, []byte(pemBlockBegin))
	w.sawPrivateKeySuffix = w.sawPrivateKeySuffix || bytes.Contains(boundary, []byte(privateKeyHeaderSuffix)) || bytes.Contains(chunk, []byte(privateKeyHeaderSuffix))
	tail := chunk
	if len(chunk) < tailSize {
		tail = boundary
	}
	w.markerTail = append(w.markerTail[:0], tail[max(len(tail)-tailSize, 0):]...)
}

func (w *hookLogWriter) emitLocked() {
	if w.oversizedLine {
		// A retained prefix could contain part of a secret or hide a key block.
		w.inPrivateKey = w.inPrivateKey || (w.sawPEMBegin && w.sawPrivateKeySuffix)
		w.oversizedLine = false
		w.markerTail = w.markerTail[:0]
		w.sawPEMBegin = false
		w.sawPrivateKeySuffix = false
		if w.logFn != nil && !w.inPrivateKey {
			w.logFn("[REDACTED oversized command output]")
		}
		return
	}
	line := strings.TrimRight(w.buf.String(), "\r")
	w.buf.Reset()
	if line == "" || w.logFn == nil {
		return
	}
	if privateKeyBeginRegexp.MatchString(line) {
		if !privateKeyEndRegexp.MatchString(line) {
			w.inPrivateKey = true
		}
		w.logFn("[REDACTED PRIVATE KEY]")
		return
	}
	if w.inPrivateKey {
		if privateKeyEndRegexp.MatchString(line) {
			w.inPrivateKey = false
		}
		return
	}
	w.logFn(w.redactor.sanitizeLine(line))
}

func (w *hookLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.oversizedLine || w.buf.Len() > 0 {
		w.emitLocked()
	}
}
