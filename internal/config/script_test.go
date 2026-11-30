package config

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestScriptConfiguration(t *testing.T) {
	cfg := FileConfig{ScriptTimeout: 30 * time.Second, ScriptMaxRows: 42, ScriptMaxBytes: 4096}
	options, err := cfg.ScriptOptions()
	if err != nil || options.Timeout != 30*time.Second || options.MaxRows != 42 || options.MaxBytes != 4096 {
		t.Fatalf("%+v %v", options, err)
	}
	for _, cfg := range []FileConfig{{ScriptTimeout: -time.Second}, {ScriptMaxRows: -1}, {ScriptMaxBytes: -1}} {
		if _, err = cfg.ScriptOptions(); err == nil {
			t.Fatalf("accepted %+v", cfg)
		}
	}
}

func TestReadScriptTimeout(t *testing.T) {
	const env = "MIGRATE_TEST_SCRIPT_TIMEOUT"
	unsetEnvForTest(t, env)
	for _, format := range []struct {
		filename string
		content  string
	}{
		{DefaultYAMLFilename, "data_source_name: example\nscript_timeout: %q\n"},
		{DefaultJSONFilename, `{"data_source_name":"example","script_timeout":%q}`},
	} {
		for _, tc := range []struct {
			name string
			raw  string
			want time.Duration
		}{
			{"duration", "30s", 30 * time.Second},
			{"default", "", 5 * time.Minute},
			{"env fallback", "${" + env + ":45s}", 45 * time.Second},
			{"invalid", "invalid", 0},
			{"explicit zero", "0s", 0},
			{"negative", "-1s", 0},
		} {
			t.Run(format.filename+"/"+tc.name, func(t *testing.T) {
				path := writeConfigTestFile(t, t.TempDir(), format.filename, fmt.Sprintf(format.content, tc.raw))
				cfg, err := Read(path, "")
				if tc.want == 0 {
					if err == nil || !strings.Contains(err.Error(), "script_timeout must be a positive duration") {
						t.Fatalf("expected script_timeout validation error, got %v", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				options, err := cfg.ScriptOptions()
				if err != nil || options.Timeout != tc.want {
					t.Fatalf("script timeout = %v, err = %v, want %v", options.Timeout, err, tc.want)
				}
			})
		}
	}
}
