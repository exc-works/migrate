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

	godefault "github.com/exc-works/go-default"
	"github.com/exc-works/migrate/internal/tunnel"
	"github.com/go-playground/validator/v10"
)

var configValidator = validator.New(validator.WithRequiredStructEnabled())

// GitHubConfig controls how the CLI reads a GitHub migration source.
type GitHubConfig struct {
	Transport       string          `json:"transport,omitempty" yaml:"transport,omitempty"`
	SSH             GitHubSSHConfig `json:"ssh,omitzero" yaml:"ssh,omitempty"`
	Mode            string          `json:"mode,omitempty" yaml:"mode,omitempty"`
	MaxArchiveBytes int64           `json:"max_archive_bytes,omitempty" yaml:"max_archive_bytes,omitempty"`
}

type GitHubSSHConfig struct {
	Host string `json:"host,omitempty" yaml:"host,omitempty"`
}

// FileConfig is the YAML or JSON configuration for a migration project.
type FileConfig struct {
	DataSources       map[string]DataSourceConfig `json:"data_sources,omitempty" yaml:"data_sources,omitempty" mapstructure:"-" validate:"omitnil,min=1"`
	SSHTunnel         *tunnel.Options             `json:"ssh_tunnel,omitempty" yaml:"ssh_tunnel,omitempty" mapstructure:"-"`
	SchemaName        string                      `json:"schema_name" yaml:"schema_name" default:"migration_schema"`
	Dialect           string                      `json:"dialect" yaml:"dialect" default:"postgres"`
	DataSourceName    string                      `json:"data_source_name,omitempty" yaml:"data_source_name,omitempty"`
	WorkingDirectory  string                      `json:"working_directory" yaml:"working_directory"`
	MigrateOutOfOrder bool                        `json:"migrate_out_of_order" yaml:"migrate_out_of_order"`
	LoggerLevel       string                      `json:"logger_level" yaml:"logger_level" default:"info"`
	MigrationSource   string                      `json:"migration_source" yaml:"migration_source" default:"migrations"`
	ScriptTimeout     time.Duration               `json:"-" yaml:"-" mapstructure:"script_timeout"`
	ScriptMaxRows     int                         `json:"script_max_rows,omitempty" yaml:"script_max_rows,omitempty"`
	ScriptMaxBytes    int64                       `json:"script_max_bytes,omitempty" yaml:"script_max_bytes,omitempty"`

	// MigrationSourceMaxTotalBytes sets the total content limit for remote directories.
	MigrationSourceMaxTotalBytes int64 `json:"migration_source_max_total_bytes,omitempty" yaml:"migration_source_max_total_bytes,omitempty"`

	MigrationSourceMaxEntries int64 `json:"migration_source_max_entries,omitempty" yaml:"migration_source_max_entries,omitempty"`

	GitHub GitHubConfig `json:"github,omitzero" yaml:"github,omitempty"`

	// ErrorHookTimeout is the shared time limit for the hooks in an error phase.
	// Zero lets the migration service use its default.
	ErrorHookTimeout time.Duration `json:"-" yaml:"-" mapstructure:"error_hook_timeout"`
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
		if err := configValidator.StructPartial(cfg, "DataSources"); err != nil {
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

// ReadProject reads migration-generation settings and defers environment expansion.
// Database commands use Read to resolve the full configuration.
func ReadProject(path, workingDir string) (*FileConfig, error) {
	cfg, _, err := readProject(path, workingDir, false)
	return cfg, err
}

func readProject(path, workingDir string, expandEnv bool) (*FileConfig, string, error) {
	content, resolvedPath, err := readConfigFile(path, workingDir)
	if err != nil {
		return nil, "", err
	}
	cfg := FileConfig{WorkingDirectory: workingDir}
	if err := decodeConfig(resolvedPath, content, &cfg, expandEnv); err != nil {
		return nil, "", err
	}
	if err := godefault.Struct(&cfg); err != nil {
		return nil, "", fmt.Errorf("apply configuration defaults: %w", err)
	}
	if _, err := cfg.ScriptOptions(); err != nil {
		return nil, "", err
	}
	if err := validateHooksStructure(&cfg); err != nil {
		return nil, "", err
	}
	return &cfg, resolvedPath, nil
}

func resolveTunnelConfig(o *tunnel.Options, base string) error {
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
	cfg := FileConfig{
		DataSourceName: "host=127.0.0.1 port=5432 user=${DB_USER:postgres} password=${DB_PASSWORD:change_me} dbname=${DB_NAME:postgres} sslmode=disable",
	}
	if err := godefault.Struct(&cfg); err != nil {
		panic(err)
	}
	return cfg
}
