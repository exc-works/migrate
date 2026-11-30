package config

import (
	"bytes"
	"errors"
	"fmt"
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

func decodeConfig(path string, content []byte, cfg *FileConfig, expandTimeoutEnv bool) error {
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
	decodeHook := durationDecodeHook(expandTimeoutEnv)
	decodeOptions := func(options *mapstructure.DecoderConfig) {
		options.TagName = "mapstructure," + format
		options.WeaklyTypedInput = false
		options.ZeroFields = true
		options.DecodeHook = decodeHook
	}
	err := reader.Unmarshal(cfg, decodeOptions)
	// Decode connection maps as units so empty maps reach connection validation.
	if err == nil {
		err = reader.UnmarshalKey("data_sources", &cfg.DataSources, decodeOptions)
	}
	if err == nil {
		err = reader.UnmarshalKey("ssh_tunnel", &cfg.SSHTunnel, decodeOptions)
	}
	if err == nil {
		return nil
	}
	var fieldErr *mapstructure.DecodeError
	if errors.As(err, &fieldErr) {
		switch fieldErr.Unwrap() {
		case errInvalidDuration:
			return fmt.Errorf("%s %w", fieldErr.Name(), errInvalidDuration)
		case errMissingDurationEnv:
			return fmt.Errorf("%w in %s configuration", errMissingDurationEnv, fieldErr.Name())
		}
	}
	return fmt.Errorf("invalid %s configuration field types", strings.ToUpper(format))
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
	errInvalidDuration    = errors.New("must be a positive duration")
	errMissingDurationEnv = errors.New("missing environment variable")
)

func durationDecodeHook(expandEnv bool) mapstructure.DecodeHookFunc {
	durationType := reflect.TypeFor[time.Duration]()
	parseDuration := mapstructure.StringToTimeDurationHookFunc()
	expand := func(_, to reflect.Type, data any) (any, error) {
		if to != durationType {
			return data, nil
		}
		raw, ok := data.(string)
		if !ok {
			return nil, errInvalidDuration
		}
		raw = strings.TrimSpace(raw)
		if raw == "" || (!expandEnv && envPattern.MatchString(raw)) {
			return time.Duration(0), nil
		}
		if !expandEnv {
			return raw, nil
		}
		expanded, err := ReplaceEnvVar(raw)
		if err != nil {
			return nil, errMissingDurationEnv
		}
		return strings.TrimSpace(expanded), nil
	}
	parse := func(from, to reflect.Value) (any, error) {
		if to.Type() != durationType || from.Kind() != reflect.String {
			return from.Interface(), nil
		}
		value, err := mapstructure.DecodeHookExec(parseDuration, from, to)
		if err != nil || value.(time.Duration) <= 0 {
			return nil, errInvalidDuration
		}
		return value, nil
	}
	return mapstructure.ComposeDecodeHookFunc(expand, parse)
}
