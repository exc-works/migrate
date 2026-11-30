package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func TestHookConfigKindPanicsWhenNoKindIsSet(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Kind did not panic for a hook without an execution kind")
		}
	}()
	HookConfig{}.Kind()
}

func TestHooksConfigYAMLAndJSONEquivalenceAndPathResolution(t *testing.T) {
	t.Setenv("TEST_HOOK_TIMEOUT", "12s")
	t.Setenv("TEST_HOOK_SCRIPT", "hooks/verify.ts")
	t.Setenv("TEST_HOOK_ARG", "started")

	input := FileConfig{
		Dialect:          "postgres",
		DataSourceName:   "example-dsn",
		ErrorHookTimeout: 45 * time.Second,
		Hooks: &HooksConfig{
			BeforeUp: []HookConfig{{
				Name:    "notify",
				Command: []string{"./scripts/notify.sh", "${TEST_HOOK_ARG}"},
				Timeout: "${TEST_HOOK_TIMEOUT}",
			}},
			BeforeEachUp:       []HookConfig{{Name: "audit-begin", SQL: "hooks/begin.sql"}},
			AfterEachUp:        []HookConfig{{Name: "verify", Script: "${TEST_HOOK_SCRIPT}"}},
			AfterEachUpError:   []HookConfig{{SQL: "hooks/step_err.sql"}},
			AfterUp:            []HookConfig{{SQL: "hooks/after_up.sql"}},
			AfterUpError:       []HookConfig{{Command: []string{"./scripts/alert.sh"}, WorkingDir: "scripts"}},
			BeforeDown:         []HookConfig{{SQL: "hooks/before_down.sql"}},
			BeforeEachDown:     []HookConfig{{SQL: "hooks/before_each_down.sql"}},
			AfterEachDown:      []HookConfig{{Script: "hooks/after_each_down.mjs"}},
			AfterEachDownError: []HookConfig{{SQL: "hooks/after_each_down_err.sql"}},
			AfterDown:          []HookConfig{{Script: "hooks/after_down.js"}},
			AfterDownError:     []HookConfig{{Command: []string{"./scripts/down_alert.sh"}}},
		},
	}

	jsonBytes, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	yamlBytes, err := yaml.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsonBytes), `"error_hook_timeout":"45s"`) ||
		!strings.Contains(string(yamlBytes), "error_hook_timeout: 45s") {
		t.Fatal("expected the timeout to be serialized as duration text in both formats")
	}

	dir := t.TempDir()
	sub := filepath.Join(dir, "conf")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	jsonPath := writeConfigTestFile(t, sub, "config.json", string(jsonBytes))
	yamlPath := writeConfigTestFile(t, sub, "config.yml", string(yamlBytes))

	jsonCfg, err := Read(jsonPath, "")
	if err != nil {
		t.Fatalf("read json: %v", err)
	}
	yamlCfg, err := Read(yamlPath, "")
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	if !reflect.DeepEqual(jsonCfg, yamlCfg) {
		t.Fatalf("JSON and YAML hook configs differ: json=%+v yaml=%+v", jsonCfg.Hooks, yamlCfg.Hooks)
	}

	if yamlCfg.ErrorHookTimeout != 45*time.Second {
		t.Fatalf("expected error_hook_timeout=45s, got %v", yamlCfg.ErrorHookTimeout)
	}

	beforeUp := yamlCfg.Hooks.BeforeUp[0]
	if beforeUp.ParsedTimeout != 12*time.Second {
		t.Fatalf("expected hook timeout 12s, got %v", beforeUp.ParsedTimeout)
	}
	if beforeUp.Command[1] != "started" {
		t.Fatalf("expected expanded command arg, got %q", beforeUp.Command[1])
	}
	if beforeUp.ResolvedWorkingDir != sub {
		t.Fatalf("expected default working dir %q, got %q", sub, beforeUp.ResolvedWorkingDir)
	}

	afterEach := yamlCfg.Hooks.AfterEachUp[0]
	if afterEach.Script != "hooks/verify.ts" {
		t.Fatalf("expected display script path preserved, got %q", afterEach.Script)
	}
	if afterEach.ResolvedPath != filepath.Join(sub, "hooks/verify.ts") {
		t.Fatalf("expected resolved script path %q, got %q", filepath.Join(sub, "hooks/verify.ts"), afterEach.ResolvedPath)
	}

	afterUpErr := yamlCfg.Hooks.AfterUpError[0]
	if afterUpErr.ResolvedWorkingDir != filepath.Join(sub, "scripts") {
		t.Fatalf("expected resolved working_dir %q, got %q", filepath.Join(sub, "scripts"), afterUpErr.ResolvedWorkingDir)
	}
}

func TestHooksConfigValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantSub string
	}{
		{
			name:    "invalid error_hook_timeout",
			yaml:    "data_source_name: dsn\nerror_hook_timeout: -5s\n",
			wantSub: "error_hook_timeout",
		},
		{
			name:    "zero error_hook_timeout",
			yaml:    "data_source_name: dsn\nerror_hook_timeout: 0s\n",
			wantSub: "error_hook_timeout",
		},
		{
			name: "unknown phase key",
			yaml: `data_source_name: dsn
hooks:
  before_upp:
    - sql: a.sql
`,
			wantSub: "invalid YAML configuration at line 3",
		},
		{
			name: "unknown hook field",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - cmd: ["echo"]
`,
			wantSub: "invalid YAML configuration at line 4",
		},
		{
			name: "none of sql script command",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - name: empty
`,
			wantSub: "exactly one",
		},
		{
			name: "mutually exclusive sql and script",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - sql: a.sql
      script: b.ts
`,
			wantSub: "exactly one",
		},
		{
			name: "mutually exclusive sql and empty command",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - sql: a.sql
      command: []
`,
			wantSub: "exactly one",
		},
		{
			name: "empty command slice",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - command: []
`,
			wantSub: "nonempty executable",
		},
		{
			name: "blank command executable",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - command: ["   "]
`,
			wantSub: "nonempty executable",
		},
		{
			name: "working_dir on sql hook",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - sql: a.sql
      working_dir: sub
`,
			wantSub: "working_dir",
		},
		{
			name: "working_dir on script hook",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - script: a.ts
      working_dir: sub
`,
			wantSub: "working_dir",
		},
		{
			name: "invalid hook timeout",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - sql: a.sql
      timeout: 0s
`,
			wantSub: "positive duration",
		},
		{
			name: "unsupported script extension",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - script: a.py
`,
			wantSub: "unsupported script extension",
		},
		{
			name: "missing env var in hook",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - sql: "${MISSING_HOOK_ENV_VAR}"
`,
			wantSub: "missing environment variable",
		},
		{
			name: "unsupported tilde user path",
			yaml: `data_source_name: dsn
hooks:
  before_up:
    - sql: "~other/a.sql"
`,
			wantSub: "tilde",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeConfigTestFile(t, dir, DefaultYAMLFilename, tc.yaml)
			_, err := Read(path, "")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSub, err)
			}
			if strings.Contains(err.Error(), dir) {
				t.Fatalf("error leaked local temp dir path: %v", err)
			}
		})
	}
}

func TestHooksConfigMultiSourceTargetIsolation(t *testing.T) {
	dir := t.TempDir()
	content := `
dialect: postgres
error_hook_timeout: 20s
hooks:
  before_up:
    - name: notify
      command: ["./notify.sh", "arg1"]
data_sources:
  shard_a:
    data_source_name: dsn_a
  shard_b:
    data_source_name: dsn_b
`
	path := writeConfigTestFile(t, dir, DefaultYAMLFilename, content)
	cfg, err := Read(path, "")
	if err != nil {
		t.Fatalf("read multi config: %v", err)
	}
	targets := cfg.Targets()
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}
	for _, target := range targets {
		if target.Config.ErrorHookTimeout != 20*time.Second {
			t.Fatalf("target %q got error_hook_timeout=%v, want 20s", target.Name, target.Config.ErrorHookTimeout)
		}
	}

	// Mutate target 0 hooks and ensure target 1 and parent config remain untouched.
	targets[0].Config.Hooks.BeforeUp[0].Name = "mutated"
	targets[0].Config.Hooks.BeforeUp[0].Command[1] = "mutated_arg"

	if targets[1].Config.Hooks.BeforeUp[0].Name != "notify" || targets[1].Config.Hooks.BeforeUp[0].Command[1] != "arg1" {
		t.Fatalf("target 1 hooks mutated: %+v", targets[1].Config.Hooks.BeforeUp[0])
	}
	if cfg.Hooks.BeforeUp[0].Name != "notify" || cfg.Hooks.BeforeUp[0].Command[1] != "arg1" {
		t.Fatalf("parent config hooks mutated: %+v", cfg.Hooks.BeforeUp[0])
	}
}

func TestReadProjectValidatesHookStructureWithoutEnvVars(t *testing.T) {
	dir := t.TempDir()
	valid := `data_source_name: "${UNSET_DSN}"
error_hook_timeout: "${UNSET_TIMEOUT}"
hooks:
  before_up:
    - sql: "${UNSET_SQL}"
`
	path := writeConfigTestFile(t, dir, DefaultYAMLFilename, valid)
	if _, err := ReadProject(path, ""); err != nil {
		t.Fatalf("ReadProject should allow unresolved env placeholders, got: %v", err)
	}

	invalid := `data_source_name: "${UNSET_DSN}"
hooks:
  before_up:
    - sql: a.sql
      script: b.ts
`
	writeConfigTestFile(t, dir, DefaultYAMLFilename, invalid)
	if _, err := ReadProject(path, ""); err == nil {
		t.Fatal("ReadProject should reject structurally invalid hooks")
	}
}

func TestHooksConfigJSONRejectsUnknownDuplicateAndSanitizesPath(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		wantSub string
	}{
		{
			name:    "unknown phase",
			json:    `{"data_source_name":"dsn","hooks":{"before_upp":[{"sql":"a.sql"}]}}`,
			wantSub: "unknown key",
		},
		{
			name:    "unknown hook field",
			json:    `{"data_source_name":"dsn","hooks":{"before_up":[{"cmd":["echo"]}]}}`,
			wantSub: "unknown key",
		},
		{
			name:    "duplicate phase key",
			json:    `{"data_source_name":"dsn","hooks":{"before_up":[{"sql":"a.sql"}],"before_up":[{"sql":"b.sql"}]}}`,
			wantSub: "duplicate key",
		},
		{
			name:    "duplicate hook field",
			json:    `{"data_source_name":"dsn","hooks":{"before_up":[{"sql":"first.sql","sql":"second.sql"}]}}`,
			wantSub: "duplicate key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := writeConfigTestFile(t, dir, "config.json", tc.json)
			_, err := Read(p, "")
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSub, err)
			}
			if strings.Contains(err.Error(), dir) {
				t.Fatalf("JSON hook error leaked absolute config path: %v", err)
			}
		})
	}
}

func TestHooksConfigRejectsEmptyExpandedTimeouts(t *testing.T) {
	t.Setenv("EMPTY_HOOK_TIMEOUT", "   ")
	dir := t.TempDir()

	p1 := writeConfigTestFile(t, dir, "err_timeout.yml", `data_source_name: dsn
error_hook_timeout: "${EMPTY_HOOK_TIMEOUT}"
`)
	if _, err := Read(p1, ""); err == nil || !strings.Contains(err.Error(), "error_hook_timeout") {
		t.Fatalf("expected error_hook_timeout error on empty env expansion, got: %v", err)
	}

	p2 := writeConfigTestFile(t, dir, "hook_timeout.yml", `data_source_name: dsn
hooks:
  before_up:
    - command: ["echo", "hi"]
      timeout: "${EMPTY_HOOK_TIMEOUT}"
`)
	if _, err := Read(p2, ""); err == nil || !strings.Contains(err.Error(), "positive duration") {
		t.Fatalf("expected hook timeout error on empty env expansion, got: %v", err)
	}
}

func TestErrorHookTimeoutExpandsEnvironmentInRead(t *testing.T) {
	const envKey = "MIGRATE_TEST_ERROR_HOOK_TIMEOUT"
	unsetEnvForTest(t, envKey)
	for _, tc := range []struct {
		filename string
		content  string
	}{
		{DefaultYAMLFilename, `data_source_name: dsn
error_hook_timeout: "${` + envKey + `:45s}"
`},
		{DefaultJSONFilename, `{"data_source_name":"dsn","error_hook_timeout":"${` + envKey + `:45s}"}`},
	} {
		t.Run(tc.filename, func(t *testing.T) {
			path := writeConfigTestFile(t, t.TempDir(), tc.filename, tc.content)
			project, err := ReadProject(path, "")
			if err != nil || project.ErrorHookTimeout != 0 {
				t.Fatalf("ReadProject should defer environment expansion, got %+v, err=%v", project, err)
			}
			cfg, err := Read(path, "")
			if err != nil || cfg.ErrorHookTimeout != 45*time.Second {
				t.Fatalf("expected the fallback of 45s, got %+v, err=%v", cfg, err)
			}
			t.Setenv(envKey, "1m30s")
			cfg, err = Read(path, "")
			if err != nil || cfg.ErrorHookTimeout != 90*time.Second {
				t.Fatalf("expected the environment value of 90s, got %+v, err=%v", cfg, err)
			}
		})
	}
}
