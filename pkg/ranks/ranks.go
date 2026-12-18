// Package ranks orders siblings with fractional ranks: strings that sort
// byte by byte, so that one can always be made between two others without
// renumbering. See README.md.
package ranks

import (
	"errors"
	"strings"
)

// digits are the rank characters, in byte order.
const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// ErrInvalid is returned when a rank holds another character than a
// digit, ends with the lowest digit, or when `before` is not lower than
// `after`.
var ErrInvalid = errors.New("invalid ranks")

// Between returns a rank strictly between `before` and `after`. An empty
// `before` means "first", an empty `after` "last". Ranks never end with
// "0", so that one can always be made before any of them.
func Between(before, after string) (string, error) {
	if !valid(before) || !valid(after) || (after != "" && before >= after) {
		return "", ErrInvalid
	}
	var out strings.Builder
	for i := 0; ; i++ {
		low := digitAt(before, i, 0)
		high := len(digits)
		if after != "" {
			high = digitAt(after, i, 0)
		}
		if low == high {
			out.WriteByte(digits[low])
			continue
		}
		if high-low > 1 {
			out.WriteByte(digits[(low+high)/2])
			return out.String(), nil
		}
		// Adjacent digits: keep the lower one, then anything above the
		// rest of `before` fits.
		out.WriteByte(digits[low])
		after = ""
	}
}

// After returns a rank after `before` (empty: the first rank).
func After(before string) (string, error) {
	return Between(before, "")
}

// digitAt is the value of the digit at `i` in `s`, or `missing` past its end.
func digitAt(s string, i, missing int) int {
	if i >= len(s) {
		return missing
	}
	return strings.IndexByte(digits, s[i])
}

// valid tells whether a rank holds only digits and does not end with "0".
func valid(s string) bool {
	for i := range len(s) {
		if strings.IndexByte(digits, s[i]) < 0 {
			return false
		}
	}
	return s == "" || s[len(s)-1] != '0'
}
