package config

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

const (
	FormatYAML = "yaml"
	FormatJSON = "json"

	ExtensionYML  = ".yml"
	ExtensionYAML = ".yaml"
	ExtensionJSON = ".json"

	DefaultYAMLFilename            = "migration_config" + ExtensionYML
	DefaultYAMLAlternativeFilename = "migration_config" + ExtensionYAML
	DefaultJSONFilename            = "migration_config" + ExtensionJSON
)

func readConfigFile(path, workingDir string) ([]byte, string, error) {
	if path != "" {
		if workingDir != "" {
			path = filepath.Join(workingDir, path)
		}
		content, err := os.ReadFile(path)
		return content, path, err
	}
	for _, name := range []string{DefaultYAMLFilename, DefaultYAMLAlternativeFilename, DefaultJSONFilename} {
		candidate := filepath.Join(workingDir, name)
		content, err := os.ReadFile(candidate)
		if os.IsNotExist(err) {
			if _, statErr := os.Lstat(candidate); os.IsNotExist(statErr) {
				continue
			}
			return nil, candidate, errors.New("cannot read discovered configuration file")
		}
		return content, candidate, err
	}
	return nil, "", &os.PathError{
		Op:   "open",
		Path: DefaultYAMLFilename + ", " + DefaultYAMLAlternativeFilename + ", " + DefaultJSONFilename,
		Err:  os.ErrNotExist,
	}
}

func decodeConfig(path string, content []byte, cfg *FileConfig, expandEnv bool) error {
	format := FormatJSON
	switch strings.ToLower(filepath.Ext(path)) {
	case ExtensionYML, ExtensionYAML:
		format = FormatYAML
	}
	reader := viper.New()
	reader.SetConfigType(format)
	if err := reader.ReadConfig(bytes.NewReader(content)); err != nil {
		if format == FormatJSON {
			return formatJSONConfigError(path, content, err)
		}
		return invalidYAML(err)
	}
	// Early PR examples used flat keys. Report their replacements so a stale
	// download limit cannot silently fall back to its default.
	for _, field := range []string{"mode", "max_archive_bytes"} {
		old := "github_source_" + field
		if reader.IsSet(old) {
			return fmt.Errorf("replace %s with github.%s", old, field)
		}
	}
	if cfg.WorkingDirectory != "" {
		reader.Set("working_directory", resolvedConfigValue(cfg.WorkingDirectory))
	}
	// mapstructure converts fractional numbers to integers by truncation.
	// In particular, a fraction below one would silently select the default limit.
	for _, key := range []string{"migration_source_max_total_bytes", "migration_source_max_entries", "github.max_archive_bytes"} {
		if n, ok := reader.Get(key).(float64); ok && (math.Trunc(n) != n || n >= 1<<63 || n < 0) {
			return fmt.Errorf("%s must be a non-negative integer", key)
		}
	}
	options := configDecodeOptions(format, expandEnv)
	err := reader.Unmarshal(cfg, options)
	// Read connection maps by key to retain empty entries for validation.
	if err == nil {
		err = reader.UnmarshalKey("data_sources", &cfg.DataSources, options)
	}
	if err == nil {
		sshOptions := configDecodeOptions(format, expandEnv && usesSharedTunnel(cfg.DataSources))
		err = reader.UnmarshalKey("ssh_tunnel", &cfg.SSHTunnel, sshOptions)
	}
	if err == nil {
		return nil
	}
	var fieldErr *mapstructure.DecodeError
	if errors.As(err, &fieldErr) {
		switch fieldErr.Unwrap() {
		case errInvalidDuration:
			if hook, ok := strings.CutPrefix(fieldErr.Name(), "hooks."); ok {
				return fmt.Errorf("hook %s: timeout %w", strings.TrimSuffix(hook, ".timeout"), errInvalidDuration)
			}
			return fmt.Errorf("%s %w", fieldErr.Name(), errInvalidDuration)
		case errMissingConfigEnv:
			field := fieldErr.Name()
			if field == "" {
				return errMissingConfigEnv
			}
			// Map keys may be supplied by the user. Report only the field name.
			return fmt.Errorf("%w in %s configuration", errMissingConfigEnv, field[strings.LastIndex(field, ".")+1:])
		}
	}
	return fmt.Errorf("invalid %s configuration field types", strings.ToUpper(format))
}

func configDecodeOptions(format string, expandEnv bool) viper.DecoderConfigOption {
	decodeHook := mapstructure.ComposeDecodeHookFunc(
		environmentDecodeHook(expandEnv),
		durationDecodeHook(expandEnv),
	)
	return func(options *mapstructure.DecoderConfig) {
		options.TagName = "mapstructure," + format
		options.WeaklyTypedInput = false
		options.ZeroFields = true
		options.DecodeHook = decodeHook
	}
}

// YAML errors can contain scalar values, including credentials. Report only a
// location extracted from the diagnostic, never its message or cause chain.
var yamlErrorLine = regexp.MustCompile(`line ([0-9]+)(?:[: ,]|$)`)

func invalidYAML(err error) error {
	if match := yamlErrorLine.FindStringSubmatch(err.Error()); len(match) == 2 {
		return fmt.Errorf("invalid YAML configuration at line %s", match[1])
	}
	return errors.New("invalid YAML configuration")
}

var (
	errInvalidDuration  = errors.New("must be a positive duration")
	errMissingConfigEnv = errors.New("missing environment variable")
)

// Resolved text skips expansion and preserves whether a timeout expanded to empty.
type resolvedConfigValue string

// Data source names are map keys, and remain literal during value expansion.
type dataSourceKey string

func environmentDecodeHook(expandEnv bool) mapstructure.DecodeHookFuncType {
	dataSourcesType := reflect.TypeFor[map[string]DataSourceConfig]()
	return func(_, to reflect.Type, data any) (any, error) {
		if !expandEnv {
			return data, nil
		}
		if to == dataSourcesType {
			if sources, ok := data.(map[string]any); ok {
				values := make(map[dataSourceKey]any, len(sources))
				for name, value := range sources {
					values[dataSourceKey(name)] = value
				}
				return values, nil
			}
		}
		raw, ok := data.(string)
		if !ok || !envPattern.MatchString(raw) {
			return data, nil
		}
		expanded, err := ReplaceEnvVar(raw)
		if err != nil {
			return nil, errMissingConfigEnv
		}
		return resolvedConfigValue(expanded), nil
	}
}

func durationDecodeHook(expandEnv bool) mapstructure.DecodeHookFuncValue {
	durationType := reflect.TypeFor[time.Duration]()
	parseDuration := mapstructure.StringToTimeDurationHookFunc()
	return func(from, to reflect.Value) (any, error) {
		if to.Type() != durationType {
			return from.Interface(), nil
		}
		var raw string
		switch value := from.Interface().(type) {
		case string:
			if value == "" || (!expandEnv && envPattern.MatchString(value)) {
				return time.Duration(0), nil
			}
			raw = value
		case resolvedConfigValue:
			raw = string(value)
		default:
			return nil, errInvalidDuration
		}
		value, err := mapstructure.DecodeHookExec(parseDuration, reflect.ValueOf(strings.TrimSpace(raw)), to)
		if err != nil || value.(time.Duration) <= 0 {
			return nil, errInvalidDuration
		}
		return value, nil
	}
}
