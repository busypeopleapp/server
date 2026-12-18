package settings

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrInvalidKey is returned when trying to manipulate a setting with an invalid key.
	ErrInvalidKey = errors.New("invalid key")

	minKeyLength = 3
	maxKeyLength = 255
)

// Key is a setting key.
type Key string

// SplitKey splits a composite key "category.key" into its category and key parts.
// Returns ErrInvalidKey if the key does not contain exactly one dot separator.
func SplitKey(composite Key) (Key, Key, error) {
	parts := strings.SplitN(string(composite), ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("%w: key must be in the format category.key", ErrInvalidKey)
	}
	return Key(parts[0]), Key(parts[1]), nil
}

// Valid checks if key is valid.
func (k Key) Valid() error {
	name := string(k)
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: empty key", ErrInvalidKey)
	}
	if len(name) < minKeyLength {
		return fmt.Errorf("%w: key must be at least %d characters", ErrInvalidKey, minKeyLength)
	}
	if len(name) > maxKeyLength {
		return fmt.Errorf("%w: key must be at most %d characters", ErrInvalidKey, maxKeyLength)
	}
	for part := range strings.SplitSeq(name, ".") {
		if part == "" {
			return fmt.Errorf("%w: name cannot contain consecutive dots", ErrInvalidKey)
		}
		for _, char := range part {
			if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '_' {
				return fmt.Errorf("%w: name must only contain a-z 0-9 underscore and dots", ErrInvalidKey)
			}
		}
	}
	return nil
}
