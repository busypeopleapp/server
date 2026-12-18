// Package config holds specific configuration variable types.
package config

import (
	"errors"
	"fmt"
	"strings"

	"github.com/caarlos0/env/v10"
	"github.com/go-playground/validator/v10"
)

var (
	// ErrParsing is returned when parser failed to read environment value.
	ErrParsing = errors.New("failed to parse environment value")
	// ErrValidation is returned when validator failed to validate read value.
	ErrValidation = errors.New("failed to validate environment value")
)

// Parse parses a config (github.com/caarlos0/env/v11) and
// validates it (github.com/go-playground/validator/v10).
// If prefix is not empty, it will be used as name prefix, eg :
// Parse() => "WORLD"
// Parse("hello") => "HELLO_WORLD".
// Parse(" HELLO ") => "HELLO_WORLD".
// Do not use "_" in prefix as it would be doubled :
// Parse("HELLO_") => "HELLO__WORLD".
func Parse[T any](prefix ...string) (T, error) {
	config := *new(T)

	parseOpts := env.Options{}
	if len(prefix) > 0 {
		parseOpts.Prefix = fmt.Sprintf("%s_", strings.ToUpper(strings.TrimSpace(prefix[0])))
	}

	if err := env.ParseWithOptions(&config, parseOpts); err != nil {
		return config, fmt.Errorf("%w: %w", ErrParsing, err)
	}

	validate := validator.New()
	if err := validate.Struct(config); err != nil {
		return config, fmt.Errorf("%w: %w", ErrValidation, err)
	}

	return config, nil
}
