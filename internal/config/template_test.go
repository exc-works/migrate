package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/exc-works/migrate/internal/tunnel"
)

func TestTemplateDestination(t *testing.T) {
	for _, tc := range []struct{ name, format, wantName, wantFormat string }{
		{"", "", DefaultYAMLFilename, FormatYAML},
		{"", FormatYAML, DefaultYAMLFilename, FormatYAML},
		{"", FormatJSON, DefaultJSONFilename, FormatJSON},
		{"example.yaml", "", "example.yaml", FormatYAML},
		{"example.yml", "", "example.yml", FormatYAML},
		{"example.json", "", "example.json", FormatJSON},
		{"legacy.conf", "", "legacy.conf", FormatJSON},
	} {
		name, format, err := TemplateDestination(tc.name, tc.format)
		if err != nil || name != tc.wantName || format != tc.wantFormat {
			t.Fatalf("%+v: %s %s %v", tc, name, format, err)
		}
	}
	for _, tc := range []struct{ name, format string }{{"example.json", FormatYAML}, {"example.yml", FormatJSON}, {"", "unknown"}, {"legacy.conf", FormatYAML}} {
		if _, _, err := TemplateDestination(tc.name, tc.format); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestTemplateMatrixRoundTrips(t *testing.T) {
	for key, value := range map[string]string{
		"DATABASE_DSN": "single-example", "SHARD_0_DSN": "a-example", "SHARD_1_DSN": "b-example",
		"SSH_HOST": "bastion.example", "SSH_USER": "example", "SSH_KEY_FILE": "keys/example", "SSH_PROXY_ADDRESS": "proxy.example:1080",
	} {
		t.Setenv(key, value)
	}
	for _, multi := range []bool{false, true} {
		for _, auth := range []string{"", tunnel.AuthAgent, tunnel.AuthPrivateKey, tunnel.AuthPasswordMode} {
			for _, proxy := range []string{"", tunnel.ProxySOCKS5, tunnel.ProxyHTTP} {
				cfg, err := BuildTemplate(TemplateOptions{Multi: multi, SSH: auth != "", SSHAuth: auth, ProxyType: proxy})
				if auth == "" && proxy != "" {
					if err == nil {
						t.Fatal("accepted proxy without SSH")
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				for _, format := range []string{FormatYAML, FormatJSON} {
					data, err := RenderTemplate(cfg, format)
					if err != nil {
						t.Fatal(err)
					}
					if format == FormatJSON && !json.Valid(data) {
						t.Fatal("JSON template is not strict JSON")
					}
					if format == FormatYAML && !strings.Contains(string(data), "# hooks:") {
						t.Fatal("YAML template has no commented hook example")
					}
					filename := "config." + format
					var decoded FileConfig
					if err := decodeConfig(filename, data, &decoded, false); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(cfg, decoded) {
						t.Fatalf("%s template changes configuration", format)
					}
					path := writeConfigTestFile(t, t.TempDir(), filename, string(data))
					if _, err := Read(path, ""); err != nil {
						t.Fatalf("generated configuration cannot be read: %v", err)
					}
				}
			}
		}
	}
}

func TestTemplateEscapingAndProxyAuthentication(t *testing.T) {
	keyPath := "keys/example \"quoted\" # comment\nnext"
	cfg, err := BuildTemplate(TemplateOptions{SSH: true, SSHAuth: tunnel.AuthPrivateKey, SSHKeyFile: keyPath, SSHPassphraseEnv: "MIGRATE_EXAMPLE_PASSPHRASE", ProxyType: tunnel.ProxySOCKS5, ProxyAddress: "proxy.example:1080", ProxyUsername: "example", ProxyPasswordEnv: "MIGRATE_EXAMPLE_PROXY_PASSWORD"})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{FormatYAML, FormatJSON} {
		data, err := RenderTemplate(cfg, format)
		if err != nil {
			t.Fatal(err)
		}
		var decoded FileConfig
		if err := decodeConfig("config."+format, data, &decoded, false); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(cfg, decoded) {
			t.Fatal("template values changed during escaping")
		}
	}
}

func TestTemplateIncludesAllHookPhaseExamples(t *testing.T) {
	cfg, err := BuildTemplate(TemplateOptions{HookExamples: true})
	if err != nil || cfg.Hooks == nil {
		t.Fatalf("generate hook examples: %v", err)
	}
	phaseSlots := cfg.Hooks.phaseSlots()
	if len(phaseSlots) != 12 {
		t.Fatalf("expected 12 hook phases, got %d", len(phaseSlots))
	}
	kinds := make(map[string]bool)
	if err := validateHooksStructure(&cfg); err != nil {
		t.Fatal(err)
	}
	for _, slot := range phaseSlots {
		if len(*slot.items) == 0 {
			t.Fatalf("missing example for %s", slot.name)
		}
		for _, item := range *slot.items {
			kinds[item.Kind()] = true
		}
	}
	for _, kind := range []string{HookKindSQL, HookKindScript, HookKindCommand} {
		if !kinds[kind] {
			t.Fatalf("missing example for %s", kind)
		}
	}
	for _, format := range []string{FormatYAML, FormatJSON} {
		data, err := RenderTemplate(cfg, format)
		if err != nil {
			t.Fatal(err)
		}
		var decoded FileConfig
		if err := decodeConfig("config."+format, data, &decoded, false); err != nil || !reflect.DeepEqual(decoded.Hooks, cfg.Hooks) {
			t.Fatalf("%s hook examples did not round trip: %v", format, err)
		}
	}

	cfgWithoutHooks := cfg
	cfgWithoutHooks.Hooks = nil
	data, err := RenderTemplate(cfgWithoutHooks, FormatYAML)
	if err != nil {
		t.Fatal(err)
	}
	_, comment, found := strings.Cut(string(data), "# hooks:")
	if !found {
		t.Fatal("missing commented hook examples")
	}
	active := strings.ReplaceAll("hooks:"+comment, "\n# ", "\n")
	var decoded FileConfig
	if err := decodeConfig(DefaultYAMLFilename, []byte(active), &decoded, false); err != nil || !reflect.DeepEqual(decoded.Hooks, cfg.Hooks) {
		t.Fatalf("commented YAML examples did not round trip after uncommenting: %v", err)
	}
}

func TestTemplateRejectsInvalidCombinations(t *testing.T) {
	for _, options := range []TemplateOptions{
		{ShardCount: 3},
		{Multi: true, ShardCount: -1},
		{SSHHost: "bastion.example"},
		{SSH: true, SSHAuth: "unknown"},
		{SSH: true, SSHPort: -1},
		{SSH: true, SSHAuth: tunnel.AuthAgent, SSHKeyFile: "keys/example"},
		{SSH: true, SSHAuth: tunnel.AuthPrivateKey, SSHPasswordEnv: "MIGRATE_EXAMPLE_PASSWORD"},
		{SSH: true, ProxyType: "unknown"},
		{SSH: true, ProxyType: tunnel.ProxyHTTP, ProxyUsername: "example"},
		{SSH: true, ProxyType: tunnel.ProxyHTTP, ProxyPasswordEnv: "MIGRATE_EXAMPLE_PASSWORD"},
		{SSH: true, ProxyAddress: "proxy.example:1080"},
		{SSH: true, ProxyType: tunnel.ProxyHTTP, ProxyAddress: "proxy.example:not-a-port"},
		{SSH: true, SSHAuth: tunnel.AuthPasswordMode, SSHPasswordEnv: "invalid-name"},
	} {
		if _, err := BuildTemplate(options); err == nil {
			t.Fatalf("accepted %+v", options)
		}
	}
}

func TestTemplateShardCountsAndNames(t *testing.T) {
	for _, tc := range []struct {
		count int
		want  int
		last  string
	}{
		{0, 2, "shard_1"},
		{1, 1, "shard_0"},
		{3, 3, "shard_2"},
		{27, 27, "shard_26"},
		{703, 703, "shard_702"},
	} {
		cfg, err := BuildTemplate(TemplateOptions{Multi: true, ShardCount: tc.count})
		if err != nil || len(cfg.DataSources) != tc.want || cfg.DataSourceName != "" {
			t.Fatalf("shard count %d: got %d, error %v", tc.count, len(cfg.DataSources), err)
		}
		if cfg.DataSources["shard_0"].DataSourceName != "${SHARD_0_DSN}" || cfg.DataSources[tc.last].DataSourceName != "${"+strings.ToUpper(tc.last)+"_DSN}" {
			t.Fatalf("wrong names or environment references for count %d", tc.count)
		}
		for _, format := range []string{FormatYAML, FormatJSON} {
			data, err := RenderTemplate(cfg, format)
			if err != nil {
				t.Fatal(err)
			}
			var decoded FileConfig
			if err := decodeConfig("config."+format, data, &decoded, false); err != nil || !reflect.DeepEqual(cfg, decoded) {
				t.Fatalf("shard count %d failed %s round trip: %v", tc.count, format, err)
			}
		}
	}
}

func TestTemplatePreservesCustomProxyEnvironmentReferences(t *testing.T) {
	for _, address := range []string{"${CORP_PROXY_ADDRESS}", "proxy.example:${PROXY_PORT}", "${PROXY_HOST}:1080"} {
		t.Run(address, func(t *testing.T) {
			for _, key := range []string{"CORP_PROXY_ADDRESS", "PROXY_PORT", "PROXY_HOST"} {
				unsetEnvForTest(t, key)
			}
			cfg, err := BuildTemplate(TemplateOptions{SSH: true, ProxyType: tunnel.ProxyHTTP, ProxyAddress: address})
			if err != nil || cfg.SSHTunnel.Proxy.Address != address {
				t.Fatalf("custom proxy template rejected or changed: %v", err)
			}
		})
	}
}
