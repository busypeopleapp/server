package settings

import (
	"context"
	"fmt"
	"strings"
)

// ValidatorStringNotEmpty validates that the value is not empty if a string.
func ValidatorStringNotEmpty(_ context.Context, value any) error {
	v, ok := value.(string)
	if ok && v == "" {
		return fmt.Errorf("%w: value cannot be empty", ErrInvalidValue)
	}
	return nil
}

// ValidatorStringNotOnlySpaces validates that the value is not empty or only spaces if a string.
func ValidatorStringNotOnlySpaces(_ context.Context, value any) error {
	v, ok := value.(string)
	if ok && strings.TrimSpace(v) == "" {
		return fmt.Errorf("%w: value cannot be empty or only spaces", ErrInvalidValue)
	}
	return nil
}
