package auth

import (
	"context"
	"errors"
	"fmt"
	"math"
	"unicode"

	"github.com/alexedwards/argon2id"

	"busypeople.tech/server/thirdparty"
)

var (
	// ErrPasswordEmpty is returned when a password is empty.
	ErrPasswordEmpty = errors.New("password is empty")
	// ErrPasswordTooShort is returned when a password is too short.
	ErrPasswordTooShort = errors.New("password is too short")
	// ErrPasswordTooSimple is returned when a password is too simple (entropy bits).
	ErrPasswordTooSimple = errors.New("password is too simple")
	// ErrPasswordTooCommon is returned when a password is too common.
	ErrPasswordTooCommon = errors.New("password is too common")
)

// CryptPassword crypts a password.
func CryptPassword(password string) (string, error) {
	return argon2id.CreateHash(password, argonParams)
}

// CryptPassword crypts a password (method form for interface satisfaction).
func (i *I) CryptPassword(password string) (string, error) {
	return CryptPassword(password)
}

// ValidatePassword checks whether a given plain-text password is valid.
func (i *I) ValidatePassword(ctx context.Context, password string) error {
	if password == "" {
		return ErrPasswordEmpty
	}

	minLength, err := i.settings.GetUint8(ctx, SettingsCategory, SettingsPasswordMinLength)
	if err != nil {
		return fmt.Errorf("failed to get minimum length setting: %w", err)
	}
	if minLength > 0 && len(password) < int(minLength) {
		return ErrPasswordTooSimple
	}

	minBits, err := i.settings.GetUint16(ctx, SettingsCategory, SettingsPasswordMinEntropyBits)
	if err != nil {
		return fmt.Errorf("failed to get minimum password entropy bits setting: %w", err)
	}
	if minBits > 0 && PasswordEntropyBits(password) < minBits {
		return ErrPasswordTooSimple
	}

	allowCommon, err := i.settings.GetBool(ctx, SettingsCategory, SettingsPasswordAllowCommon)
	if err != nil {
		return fmt.Errorf("failed to get allow common passwords setting: %w", err)
	}
	if !allowCommon && thirdparty.IsCommonPassword(password) {
		return ErrPasswordTooCommon
	}

	return nil
}

// PasswordScore validates and gets a score from 0 to 1 (strenghness) for a password.
func (i *I) PasswordScore(ctx context.Context, password string) (float32, error) {
	if err := i.ValidatePassword(ctx, password); err != nil {
		return 0, err
	}

	strongBits, err := i.settings.GetUint16(ctx, SettingsCategory, SettingsPasswordStrongEntropyBits)
	if err != nil {
		return 0, fmt.Errorf("failed to get strong entropy bits setting: %w", err)
	}
	if strongBits == 0 {
		return 0.5, nil
	}

	entropy := PasswordEntropyBits(password)
	if entropy >= strongBits {
		return 1, nil
	}

	return float32(entropy) / float32(strongBits), nil
}

// PasswordEntropyBits estimates the entropy of a password based on the character
// classes it uses (lowercase, uppercase, digits, symbols) and its length.
func PasswordEntropyBits(password string) uint16 {
	var hasLower, hasUpper, hasDigit, hasSymbol bool
	for _, r := range password {
		switch {
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}

	var poolSize int
	if hasLower {
		poolSize += 26
	}
	if hasUpper {
		poolSize += 26
	}
	if hasDigit {
		poolSize += 10
	}
	if hasSymbol {
		poolSize += 32
	}
	if poolSize == 0 {
		return 0
	}
	return uint16(float64(len(password)) * math.Log2(float64(poolSize)))
}
