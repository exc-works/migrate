package config

import "github.com/exc-works/migrate/internal/script"

// ScriptOptions validates CLI limits before opening a database.
func (cfg FileConfig) ScriptOptions() (script.Options, error) {
	options := script.Options{
		Timeout:  cfg.ScriptTimeout,
		MaxRows:  cfg.ScriptMaxRows,
		MaxBytes: cfg.ScriptMaxBytes,
	}
	return options.Normalize()
}
