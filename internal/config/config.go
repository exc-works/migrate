package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/exc-works/migrate/internal/dialect"
	"github.com/exc-works/migrate/internal/tunnel"
)

// FileConfig is the YAML or JSON configuration for a migration project.
type FileConfig struct {
	DataSources       map[string]DataSourceConfig `json:"data_sources,omitempty" yaml:"data_sources,omitempty"`
	SSHTunnel         *tunnel.Options             `json:"ssh_tunnel,omitempty" yaml:"ssh_tunnel,omitempty"`
	SchemaName        string                      `json:"schema_name" yaml:"schema_name"`
	Dialect           string                      `json:"dialect" yaml:"dialect"`
	DataSourceName    string                      `json:"data_source_name,omitempty" yaml:"data_source_name,omitempty"`
	WorkingDirectory  string                      `json:"working_directory" yaml:"working_directory"`
	MigrateOutOfOrder bool                        `json:"migrate_out_of_order" yaml:"migrate_out_of_order"`
	LoggerLevel       string                      `json:"logger_level" yaml:"logger_level"`
	MigrationSource   string                      `json:"migration_source" yaml:"migration_source"`
	ScriptTimeout     string                      `json:"script_timeout,omitempty" yaml:"script_timeout,omitempty"`
	ScriptMaxRows     int                         `json:"script_max_rows,omitempty" yaml:"script_max_rows,omitempty"`
	ScriptMaxBytes    int64                       `json:"script_max_bytes,omitempty" yaml:"script_max_bytes,omitempty"`

	// ErrorHookTimeout is the shared time limit for the hooks in an error phase.
	// Zero lets the migration service use its default.
	ErrorHookTimeout time.Duration `json:"-" yaml:"-"`
	// Hooks configures the ordered lifecycle hooks for each migration target.
	Hooks *HooksConfig `json:"hooks,omitempty" yaml:"hooks,omitempty"`
}

func Read(path, workingDir string) (*FileConfig, error) {
	cfg, resolvedPath, err := readProject(path, workingDir, true)
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(resolvedPath)
	if err := resolveHooksConfig(cfg, baseDir); err != nil {
		return nil, err
	}
	if cfg.DataSources != nil {
		if cfg.DataSourceName != "" {
			return nil, errors.New("data_source_name and data_sources are mutually exclusive")
		}
		if len(cfg.DataSources) == 0 {
			return nil, errors.New("data_sources must not be empty")
		}
		for _, target := range cfg.Targets() {
			if strings.TrimSpace(target.Name) == "" {
				return nil, errors.New("data source name must not be empty")
			}
			effective := target.Config
			if err := resolveConnection(&effective, baseDir); err != nil {
				return nil, fmt.Errorf("data source %q: %w", target.Name, err)
			}
			cfg.DataSources[target.Name] = DataSourceConfig{
				DataSourceName: effective.DataSourceName,
				SSHTunnel:      effective.SSHTunnel,
			}
		}
	} else if err := resolveConnection(cfg, baseDir); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ReadProject reads migration-generation settings without expanding environment
// variables for connections or hooks. Database commands use Read.
func ReadProject(path, workingDir string) (*FileConfig, error) {
	cfg, _, err := readProject(path, workingDir, false)
	return cfg, err
}

func readProject(path, workingDir string, expandHookTimeoutEnv bool) (*FileConfig, string, error) {
	content, resolvedPath, err := readConfigFile(path, workingDir)
	if err != nil {
		return nil, "", err
	}
	var document fileConfigDocument
	if err := decodeConfig(resolvedPath, content, &document); err != nil {
		return nil, "", err
	}
	cfg := document.FileConfig
	if workingDir != "" {
		cfg.WorkingDirectory = workingDir
	}
	applyDefaults(&cfg)
	if _, err := cfg.ScriptOptions(); err != nil {
		return nil, "", err
	}
	if err := validateHooksStructure(&cfg); err != nil {
		return nil, "", err
	}
	cfg.ErrorHookTimeout, err = parseErrorHookTimeout(document.ErrorHookTimeoutText, expandHookTimeoutEnv)
	if err != nil {
		return nil, "", err
	}
	return &cfg, resolvedPath, nil
}

func resolveTunnelConfig(o *tunnel.Options, base string) error {
	fields := []*string{&o.Host, &o.User, &o.Auth.Type, &o.Auth.KeyFile, &o.KnownHostsFile, &o.ConnectTimeout, &o.KeepaliveInterval, &o.KeepaliveTimeout}
	if o.Proxy != nil {
		fields = append(fields, &o.Proxy.Type, &o.Proxy.Address, &o.Proxy.Username)
	}
	for _, field := range fields {
		value, err := ReplaceEnvVar(*field)
		if err != nil {
			return errors.New("missing environment variable in ssh_tunnel configuration")
		}
		*field = value
	}
	normalized, err := o.Normalize()
	if err != nil {
		return err
	}
	*o = normalized.Options
	for _, field := range []*string{&o.Auth.KeyFile, &o.KnownHostsFile} {
		if *field == "" {
			continue
		}
		*field, err = tunnel.ExpandPath(*field, base)
		if err != nil {
			return err
		}
	}
	return nil
}

func formatJSONConfigError(path string, content []byte, err error) error {
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) {
		return fmt.Errorf("invalid JSON in config file %q: %w", path, err)
	}

	line, column := jsonErrorLocation(content, syntaxErr.Offset)
	if strings.Contains(err.Error(), "after top-level value") {
		return fmt.Errorf(
			"invalid JSON in config file %q at line %d, column %d: extra content after the JSON object; remove non-JSON text after the closing brace: %w",
			path, line, column, err,
		)
	}
	return fmt.Errorf(
		"invalid JSON in config file %q at line %d, column %d: %w",
		path, line, column, err,
	)
}

func jsonErrorLocation(content []byte, offset int64) (int, int) {
	if offset < 1 {
		offset = 1
	}
	if max := int64(len(content)); offset > max {
		offset = max
	}

	line, column := 1, 1
	for i := int64(0); i < offset-1; i++ {
		if content[i] == '\n' {
			line++
			column = 1
			continue
		}
		column++
	}
	return line, column
}

func applyDefaults(cfg *FileConfig) {
	if cfg.SchemaName == "" {
		cfg.SchemaName = "migration_schema"
	}
	if cfg.Dialect == "" {
		cfg.Dialect = dialect.NamePostgres
	}
	if cfg.LoggerLevel == "" {
		cfg.LoggerLevel = "info"
	}
	if cfg.MigrationSource == "" {
		cfg.MigrationSource = "migrations"
	}
}

var envPattern = regexp.MustCompile(`\$\{([^:}]+)(?::([^}]*))?\}`)

func ReplaceEnvVar(in string) (string, error) {
	var replaceErr error
	out := envPattern.ReplaceAllStringFunc(in, func(match string) string {
		parts := envPattern.FindStringSubmatch(match)
		if len(parts) < 2 {
			return match
		}
		key := parts[1]
		val, ok := os.LookupEnv(key)
		if ok {
			return val
		}
		if len(parts) > 2 && parts[2] != "" {
			return parts[2]
		}
		replaceErr = fmt.Errorf("can't find env value for %s", key)
		return match
	})
	if replaceErr != nil {
		return "", replaceErr
	}
	return out, nil
}

func DefaultTemplate() FileConfig {
	return FileConfig{
		SchemaName:        "migration_schema",
		Dialect:           dialect.NamePostgres,
		DataSourceName:    "host=127.0.0.1 port=5432 user=${DB_USER:postgres} password=${DB_PASSWORD:change_me} dbname=${DB_NAME:postgres} sslmode=disable",
		MigrateOutOfOrder: false,
		LoggerLevel:       "info",
		MigrationSource:   "migrations",
	}
}
