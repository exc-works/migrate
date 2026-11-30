// Package script hosts the synchronous migration runtime.
package script

import (
	"errors"
	"time"

	godefault "github.com/exc-works/go-default"
	"github.com/go-playground/validator/v10"
)

// Options bounds execution and materialized query results. Zero values use defaults.
type Options struct {
	Timeout  time.Duration `default:"5m" validate:"gte=0"`
	MaxRows  int           `default:"1000" validate:"gte=0"`
	MaxBytes int64         `default:"16777216" validate:"gte=0"`
}

var optionsValidator = validator.New(validator.WithRequiredStructEnabled())

// Normalize validates limits before a migration plan is executed.
func (o Options) Normalize() (Options, error) {
	if err := optionsValidator.Struct(o); err != nil {
		return o, errors.New("script limits must be positive")
	}
	if err := godefault.Struct(&o); err != nil {
		return o, err
	}
	return o, nil
}
