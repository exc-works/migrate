package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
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

func decodeConfig(path string, content []byte, cfg *FileConfig, expandHookTimeoutEnv bool) error {
	format := FormatJSON
	switch strings.ToLower(filepath.Ext(path)) {
	case ExtensionYML, ExtensionYAML:
		format = FormatYAML
	}
	reader := viper.NewWithOptions(viper.WithDecoderRegistry(configDecoders{}))
	reader.SetConfigType(format)
	if err := reader.ReadConfig(bytes.NewReader(content)); err != nil {
		if format == FormatJSON {
			return formatJSONConfigError(path, content, err)
		}
		return err
	}
	err := reader.UnmarshalKey(configDocumentKey, cfg, func(options *mapstructure.DecoderConfig) {
		options.TagName = "mapstructure," + format
		options.WeaklyTypedInput = false
		options.DecodeHook = errorHookTimeoutDecodeHook(expandHookTimeoutEnv)
		if format == FormatYAML {
			options.MatchName = func(key, field string) bool { return key == field }
		}
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errInvalidErrorHookTimeout):
		return errInvalidErrorHookTimeout
	case errors.Is(err, errMissingErrorHookTimeoutEnv):
		return errMissingErrorHookTimeoutEnv
	default:
		return fmt.Errorf("invalid %s configuration field types", strings.ToUpper(format))
	}
}

const configDocumentKey = "document"

// configFields keeps the decoded mapping intact when Viper normalizes its keys.
type configFields map[string]any

type configDecoder func([]byte, map[string]any) error

func (decode configDecoder) Decode(content []byte, target map[string]any) error {
	fields := make(configFields)
	if err := decode(content, fields); err != nil {
		return err
	}
	target[configDocumentKey] = fields
	return nil
}

type configDecoders struct{}

func (configDecoders) Decoder(format string) (viper.Decoder, error) {
	switch format {
	case FormatYAML:
		return configDecoder(decodeYAML), nil
	case FormatJSON:
		return configDecoder(decodeJSON), nil
	default:
		return nil, fmt.Errorf("unsupported config format %q", format)
	}
}

func decodeJSON(content []byte, fields map[string]any) error {
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return json.Unmarshal(content, new(json.RawMessage))
		}
		return err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return json.Unmarshal(content, new(json.RawMessage))
	}
	return nil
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

func decodeYAML(content []byte, fields map[string]any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		return invalidYAML(err)
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return errors.New("YAML configuration must be a mapping")
	}
	if err := document.Decode(&fields); err != nil {
		return invalidYAML(err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("YAML configuration must contain exactly one document")
	}
	return nil
}

var (
	errInvalidErrorHookTimeout    = errors.New("error_hook_timeout must be a positive duration")
	errMissingErrorHookTimeoutEnv = errors.New("missing environment variable in error_hook_timeout configuration")
)

func errorHookTimeoutDecodeHook(expandEnv bool) mapstructure.DecodeHookFunc {
	durationType := reflect.TypeFor[time.Duration]()
	parseDuration := mapstructure.StringToTimeDurationHookFunc()
	expand := func(_, to reflect.Type, data any) (any, error) {
		if to != durationType {
			return data, nil
		}
		raw, ok := data.(string)
		if !ok {
			return nil, errInvalidErrorHookTimeout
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
			return nil, errMissingErrorHookTimeoutEnv
		}
		return strings.TrimSpace(expanded), nil
	}
	parse := func(from, to reflect.Value) (any, error) {
		if to.Type() != durationType || from.Kind() != reflect.String {
			return from.Interface(), nil
		}
		value, err := mapstructure.DecodeHookExec(parseDuration, from, to)
		if err != nil || value.(time.Duration) <= 0 {
			return nil, errInvalidErrorHookTimeout
		}
		return value, nil
	}
	return mapstructure.ComposeDecodeHookFunc(expand, parse)
}
