package labels

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// MaxNameLength is the maximum number of characters of a category or
	// value name.
	MaxNameLength = 16
	// MaxShortLength is the maximum number of characters of a short name.
	MaxShortLength = 5
)

// NormalizeName trims and normalizes (NFC) a category or value name, and
// checks it: 1 to [MaxNameLength] letters (of any language), digits, `-`,
// `_` or `.`, starting with a letter or a digit. [ErrInvalidName]
// otherwise.
func NormalizeName(name string) (string, error) {
	name = norm.NFC.String(strings.TrimSpace(name))
	if !validName(name, MaxNameLength) {
		return "", ErrInvalidName
	}
	return name, nil
}

// NormalizeShort is [NormalizeName] for short names: 1 to
// [MaxShortLength] characters. [ErrInvalidShort] otherwise.
func NormalizeShort(short string) (string, error) {
	short = norm.NFC.String(strings.TrimSpace(short))
	if !validName(short, MaxShortLength) {
		return "", ErrInvalidShort
	}
	return short, nil
}

// validName tells whether a normalized name follows the rules, with at
// most maxLength characters.
func validName(name string, maxLength int) bool {
	if name == "" || utf8.RuneCountInString(name) > maxLength {
		return false
	}
	for i, r := range name {
		if i == 0 && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
		if !isNameRune(r) {
			return false
		}
	}
	return true
}

// isNameRune tells whether r may be in a name: a letter, a digit, a mark
// (the accents of scripts NFC does not compose), `-`, `_` or `.`.
func isNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '-' || r == '_' || r == '.'
}
