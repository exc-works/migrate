package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/exc-works/migrate/internal/source"
	"go.yaml.in/yaml/v3"
)

const (
	HookKindSQL     = "sql"
	HookKindScript  = "script"
	HookKindCommand = "command"
)

// HookConfig declares one lifecycle hook. Exactly one of SQL, Script, or Command
// must be set.
type HookConfig struct {
	// Name is an optional label used in diagnostics and dry-run output.
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
	// SQL is the path to a standalone SQL file.
	SQL string `json:"sql,omitempty" yaml:"sql,omitempty"`
	// Script is the path to a JS, MJS, or TS file that exports run(db, event).
	Script string `json:"script,omitempty" yaml:"script,omitempty"`
	// Command lists the executable followed by its arguments, passed directly to the process.
	Command []string `json:"command,omitempty" yaml:"command,omitempty"`
	// Timeout is an optional positive Go duration for this hook.
	Timeout string `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	// WorkingDir applies to command hooks and defaults to the config file's directory.
	WorkingDir string `json:"working_dir,omitempty" yaml:"working_dir,omitempty"`

	// ResolvedPath is the SQL or script path resolved against the config file's directory.
	ResolvedPath string `json:"-" yaml:"-"`
	// ResolvedWorkingDir is the directory used when starting a command hook.
	ResolvedWorkingDir string `json:"-" yaml:"-"`
	// ParsedTimeout is the resolved Timeout, or zero when Timeout is omitted.
	ParsedTimeout time.Duration `json:"-" yaml:"-"`
}

// Kind returns the execution kind of a validated hook. It panics if no kind is set.
func (h HookConfig) Kind() string {
	switch {
	case strings.TrimSpace(h.SQL) != "":
		return HookKindSQL
	case strings.TrimSpace(h.Script) != "":
		return HookKindScript
	case len(h.Command) > 0:
		return HookKindCommand
	default:
		panic("hook execution kind is missing")
	}
}

func (h HookConfig) clone() HookConfig {
	copied := h
	if h.Command != nil {
		copied.Command = append([]string(nil), h.Command...)
	}
	return copied
}

// HooksConfig groups hooks by lifecycle phase for Up and Down migrations.
// Hooks within each phase run in declaration order. Fields with Each apply to
// a single migration step, and fields ending in Error handle failures.
type HooksConfig struct {
	BeforeUp           []HookConfig `json:"before_up,omitempty" yaml:"before_up,omitempty"`
	BeforeEachUp       []HookConfig `json:"before_each_up,omitempty" yaml:"before_each_up,omitempty"`
	AfterEachUp        []HookConfig `json:"after_each_up,omitempty" yaml:"after_each_up,omitempty"`
	AfterEachUpError   []HookConfig `json:"after_each_up_error,omitempty" yaml:"after_each_up_error,omitempty"`
	AfterUp            []HookConfig `json:"after_up,omitempty" yaml:"after_up,omitempty"`
	AfterUpError       []HookConfig `json:"after_up_error,omitempty" yaml:"after_up_error,omitempty"`
	BeforeDown         []HookConfig `json:"before_down,omitempty" yaml:"before_down,omitempty"`
	BeforeEachDown     []HookConfig `json:"before_each_down,omitempty" yaml:"before_each_down,omitempty"`
	AfterEachDown      []HookConfig `json:"after_each_down,omitempty" yaml:"after_each_down,omitempty"`
	AfterEachDownError []HookConfig `json:"after_each_down_error,omitempty" yaml:"after_each_down_error,omitempty"`
	AfterDown          []HookConfig `json:"after_down,omitempty" yaml:"after_down,omitempty"`
	AfterDownError     []HookConfig `json:"after_down_error,omitempty" yaml:"after_down_error,omitempty"`
}

type hookDecodeError string

func (e hookDecodeError) Error() string {
	return string(e)
}

func validateJSONObjectKeys(data []byte, allowed map[string]struct{}, errMsg string) (bool, error) {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return true, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return false, hookDecodeError(errMsg)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return false, hookDecodeError(errMsg)
	}
	seen := make(map[string]struct{})
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return false, hookDecodeError(errMsg)
		}
		key, ok := keyTok.(string)
		if !ok {
			return false, hookDecodeError(errMsg)
		}
		if _, ok := allowed[key]; !ok {
			return false, hookDecodeError(errMsg + ": unknown key")
		}
		if _, dup := seen[key]; dup {
			return false, hookDecodeError(errMsg + ": duplicate key")
		}
		seen[key] = struct{}{}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return false, hookDecodeError(errMsg)
		}
	}
	if _, err := dec.Token(); err != nil {
		return false, hookDecodeError(errMsg)
	}
	return false, nil
}

type hookConfigAlias HookConfig

var validHookConfigKeys = map[string]struct{}{
	"name":        {},
	"sql":         {},
	"script":      {},
	"command":     {},
	"timeout":     {},
	"working_dir": {},
}

func (h *HookConfig) UnmarshalJSON(data []byte) error {
	isNull, err := validateJSONObjectKeys(data, validHookConfigKeys, "invalid hook configuration")
	if err != nil {
		return err
	}
	if isNull {
		*h = HookConfig{}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var alias hookConfigAlias
	if err := dec.Decode(&alias); err != nil {
		return hookDecodeError("invalid hook configuration")
	}
	*h = HookConfig(alias)
	return nil
}

func (h *HookConfig) UnmarshalYAML(value *yaml.Node) error {
	if err := validateMappingKeys(value, validHookConfigKeys, "invalid hook configuration"); err != nil {
		return err
	}
	var alias hookConfigAlias
	if err := value.Decode(&alias); err != nil {
		return invalidYAML(err)
	}
	*h = HookConfig(alias)
	return nil
}

type hooksConfigAlias HooksConfig

var validHooksConfigKeys = map[string]struct{}{
	"before_up":             {},
	"before_each_up":        {},
	"after_each_up":         {},
	"after_each_up_error":   {},
	"after_up":              {},
	"after_up_error":        {},
	"before_down":           {},
	"before_each_down":      {},
	"after_each_down":       {},
	"after_each_down_error": {},
	"after_down":            {},
	"after_down_error":      {},
}

func (h *HooksConfig) UnmarshalJSON(data []byte) error {
	isNull, err := validateJSONObjectKeys(data, validHooksConfigKeys, "invalid hooks configuration")
	if err != nil {
		return err
	}
	if isNull {
		*h = HooksConfig{}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var alias hooksConfigAlias
	if err := dec.Decode(&alias); err != nil {
		var nested hookDecodeError
		if errors.As(err, &nested) {
			return nested
		}
		return hookDecodeError("invalid hooks configuration")
	}
	*h = HooksConfig(alias)
	return nil
}

func (h *HooksConfig) UnmarshalYAML(value *yaml.Node) error {
	if err := validateMappingKeys(value, validHooksConfigKeys, "invalid hooks configuration"); err != nil {
		return err
	}
	var alias hooksConfigAlias
	if err := value.Decode(&alias); err != nil {
		return invalidYAML(err)
	}
	*h = HooksConfig(alias)
	return nil
}

func validateMappingKeys(node *yaml.Node, allowed map[string]struct{}, errMsg string) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return errors.New(errMsg)
	}
	seen := make(map[string]struct{}, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode := node.Content[i]
		if keyNode.Kind != yaml.ScalarNode {
			return errors.New(errMsg)
		}
		if _, ok := allowed[keyNode.Value]; !ok {
			return fmt.Errorf("%s: unknown key at line %d", errMsg, keyNode.Line)
		}
		if _, dup := seen[keyNode.Value]; dup {
			return fmt.Errorf("%s: duplicate key at line %d", errMsg, keyNode.Line)
		}
		seen[keyNode.Value] = struct{}{}
	}
	return nil
}

// hookPhaseSlot pairs a config key with its hook list for validation and resolution.
type hookPhaseSlot struct {
	name  string
	items *[]HookConfig
}

func (h *HooksConfig) phaseSlots() []hookPhaseSlot {
	return []hookPhaseSlot{
		{
			name:  "before_up",
			items: &h.BeforeUp,
		},
		{
			name:  "before_each_up",
			items: &h.BeforeEachUp,
		},
		{
			name:  "after_each_up",
			items: &h.AfterEachUp,
		},
		{
			name:  "after_each_up_error",
			items: &h.AfterEachUpError,
		},
		{
			name:  "after_up",
			items: &h.AfterUp,
		},
		{
			name:  "after_up_error",
			items: &h.AfterUpError,
		},
		{
			name:  "before_down",
			items: &h.BeforeDown,
		},
		{
			name:  "before_each_down",
			items: &h.BeforeEachDown,
		},
		{
			name:  "after_each_down",
			items: &h.AfterEachDown,
		},
		{
			name:  "after_each_down_error",
			items: &h.AfterEachDownError,
		},
		{
			name:  "after_down",
			items: &h.AfterDown,
		},
		{
			name:  "after_down_error",
			items: &h.AfterDownError,
		},
	}
}

func cloneHookSlice(items []HookConfig) []HookConfig {
	if items == nil {
		return nil
	}
	out := make([]HookConfig, len(items))
	for i, item := range items {
		out[i] = item.clone()
	}
	return out
}

func cloneHooks(hooks *HooksConfig) *HooksConfig {
	if hooks == nil {
		return nil
	}
	return &HooksConfig{
		BeforeUp:           cloneHookSlice(hooks.BeforeUp),
		BeforeEachUp:       cloneHookSlice(hooks.BeforeEachUp),
		AfterEachUp:        cloneHookSlice(hooks.AfterEachUp),
		AfterEachUpError:   cloneHookSlice(hooks.AfterEachUpError),
		AfterUp:            cloneHookSlice(hooks.AfterUp),
		AfterUpError:       cloneHookSlice(hooks.AfterUpError),
		BeforeDown:         cloneHookSlice(hooks.BeforeDown),
		BeforeEachDown:     cloneHookSlice(hooks.BeforeEachDown),
		AfterEachDown:      cloneHookSlice(hooks.AfterEachDown),
		AfterEachDownError: cloneHookSlice(hooks.AfterEachDownError),
		AfterDown:          cloneHookSlice(hooks.AfterDown),
		AfterDownError:     cloneHookSlice(hooks.AfterDownError),
	}
}

// ErrorHookTimeoutDuration validates and parses cfg.ErrorHookTimeout.
// An empty string returns 0 so callers can fall back to migrate.DefaultErrorHookTimeout.
func (cfg FileConfig) ErrorHookTimeoutDuration() (time.Duration, error) {
	raw := strings.TrimSpace(cfg.ErrorHookTimeout)
	if raw == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration <= 0 {
		return 0, errors.New("error_hook_timeout must be a positive duration")
	}
	return duration, nil
}

// validateHooksStructure checks structural hook invariants that do not depend on
// environment variable expansion so ReadProject fails fast on malformed configs.
func validateHooksStructure(cfg *FileConfig) error {
	if cfg.ErrorHookTimeout != "" && !envPattern.MatchString(cfg.ErrorHookTimeout) {
		if _, err := cfg.ErrorHookTimeoutDuration(); err != nil {
			return err
		}
	}
	if cfg.Hooks == nil {
		return nil
	}
	for _, slot := range cfg.Hooks.phaseSlots() {
		for idx, item := range *slot.items {
			if err := validateHookItemStructure(slot.name, idx, item); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateHookItemStructure(phase string, idx int, item HookConfig) error {
	hasSQL := strings.TrimSpace(item.SQL) != ""
	hasScript := strings.TrimSpace(item.Script) != ""
	hasCommand := item.Command != nil
	count := 0
	if hasSQL {
		count++
	}
	if hasScript {
		count++
	}
	if hasCommand {
		count++
	}
	if count != 1 {
		return fmt.Errorf("hook %s[%d]: exactly one of sql, script, or command must be set", phase, idx)
	}
	if hasCommand {
		if len(item.Command) == 0 || (!envPattern.MatchString(item.Command[0]) && strings.TrimSpace(item.Command[0]) == "") {
			return fmt.Errorf("hook %s[%d]: command must contain a nonempty executable", phase, idx)
		}
	}
	if !hasCommand && strings.TrimSpace(item.WorkingDir) != "" {
		return fmt.Errorf("hook %s[%d]: working_dir is only allowed for command hooks", phase, idx)
	}
	if item.Timeout != "" && !envPattern.MatchString(item.Timeout) {
		duration, err := time.ParseDuration(strings.TrimSpace(item.Timeout))
		if err != nil || duration <= 0 {
			return fmt.Errorf("hook %s[%d]: timeout must be a positive duration", phase, idx)
		}
	}
	return nil
}

func resolveHooksConfig(cfg *FileConfig, base string) error {
	hadErrorHookTimeout := strings.TrimSpace(cfg.ErrorHookTimeout) != ""
	if cfg.ErrorHookTimeout != "" {
		expanded, err := ReplaceEnvVar(cfg.ErrorHookTimeout)
		if err != nil {
			return errors.New("missing environment variable in error_hook_timeout configuration")
		}
		cfg.ErrorHookTimeout = strings.TrimSpace(expanded)
	}
	if hadErrorHookTimeout && cfg.ErrorHookTimeout == "" {
		return errors.New("error_hook_timeout must be a positive duration")
	}
	if _, err := cfg.ErrorHookTimeoutDuration(); err != nil {
		return err
	}
	if cfg.Hooks == nil {
		return nil
	}
	for _, slot := range cfg.Hooks.phaseSlots() {
		items := *slot.items
		for idx := range items {
			if err := resolveHookItem(slot.name, idx, &items[idx], base); err != nil {
				return err
			}
		}
	}
	return nil
}

func resolveHookItem(phase string, idx int, item *HookConfig, base string) error {
	expandField := func(raw string) (string, error) {
		if raw == "" {
			return "", nil
		}
		out, err := ReplaceEnvVar(raw)
		if err != nil {
			return "", fmt.Errorf("hook %s[%d]: missing environment variable in configuration", phase, idx)
		}
		return out, nil
	}

	hadTimeout := strings.TrimSpace(item.Timeout) != ""

	var err error
	if item.Name, err = expandField(item.Name); err != nil {
		return err
	}
	item.Name = strings.TrimSpace(item.Name)

	if item.SQL, err = expandField(item.SQL); err != nil {
		return err
	}
	item.SQL = strings.TrimSpace(item.SQL)

	if item.Script, err = expandField(item.Script); err != nil {
		return err
	}
	item.Script = strings.TrimSpace(item.Script)

	if item.Timeout, err = expandField(item.Timeout); err != nil {
		return err
	}
	item.Timeout = strings.TrimSpace(item.Timeout)

	if item.WorkingDir, err = expandField(item.WorkingDir); err != nil {
		return err
	}
	item.WorkingDir = strings.TrimSpace(item.WorkingDir)

	if item.Command != nil {
		expandedCmd := make([]string, len(item.Command))
		for i, arg := range item.Command {
			val, err := expandField(arg)
			if err != nil {
				return err
			}
			expandedCmd[i] = val
		}
		item.Command = expandedCmd
	}

	hasSQL := item.SQL != ""
	hasScript := item.Script != ""
	hasCommand := item.Command != nil
	count := 0
	if hasSQL {
		count++
	}
	if hasScript {
		count++
	}
	if hasCommand {
		count++
	}
	if count != 1 {
		return fmt.Errorf("hook %s[%d]: exactly one of sql, script, or command must be set", phase, idx)
	}
	if !hasCommand && item.WorkingDir != "" {
		return fmt.Errorf("hook %s[%d]: working_dir is only allowed for command hooks", phase, idx)
	}
	if hadTimeout {
		duration, err := time.ParseDuration(item.Timeout)
		if err != nil || duration <= 0 {
			return fmt.Errorf("hook %s[%d]: timeout must be a positive duration", phase, idx)
		}
		item.ParsedTimeout = duration
	}

	switch {
	case hasSQL:
		if strings.ContainsRune(item.SQL, '\x00') {
			return fmt.Errorf("hook %s[%d]: invalid sql path", phase, idx)
		}
		resolved, err := resolveHookPath(item.SQL, base)
		if err != nil {
			return fmt.Errorf("hook %s[%d]: %w", phase, idx, err)
		}
		item.ResolvedPath = resolved
	case hasScript:
		if strings.ContainsRune(item.Script, '\x00') {
			return fmt.Errorf("hook %s[%d]: invalid script path", phase, idx)
		}
		if !isSupportedHookScriptExt(filepath.Ext(item.Script)) {
			return fmt.Errorf("hook %s[%d]: unsupported script extension", phase, idx)
		}
		resolved, err := resolveHookPath(item.Script, base)
		if err != nil {
			return fmt.Errorf("hook %s[%d]: %w", phase, idx, err)
		}
		item.ResolvedPath = resolved
	case hasCommand:
		if len(item.Command) == 0 || strings.TrimSpace(item.Command[0]) == "" {
			return fmt.Errorf("hook %s[%d]: command must contain a nonempty executable", phase, idx)
		}
		if strings.ContainsRune(item.WorkingDir, '\x00') {
			return fmt.Errorf("hook %s[%d]: invalid working_dir", phase, idx)
		}
		dir := base
		if item.WorkingDir != "" {
			resolved, err := resolveHookPath(item.WorkingDir, base)
			if err != nil {
				return fmt.Errorf("hook %s[%d]: %w", phase, idx, err)
			}
			dir = resolved
		}
		item.ResolvedWorkingDir = filepath.Clean(dir)
	default:
		panic("hook execution kind is missing after validation")
	}
	return nil
}

func isSupportedHookScriptExt(ext string) bool {
	switch strings.ToLower(ext) {
	case source.ExtensionJS, source.ExtensionTS, source.ExtensionMJS:
		return true
	default:
		return false
	}
}

func resolveHookPath(value, base string) (string, error) {
	if strings.HasPrefix(value, "~") {
		if value != "~" && !strings.HasPrefix(value, "~/") {
			return "", errors.New("only current-user tilde paths are supported")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("cannot resolve home directory for hook path")
		}
		value = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(value, "~"), "/"))
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(base, value)
	}
	return filepath.Clean(value), nil
}
