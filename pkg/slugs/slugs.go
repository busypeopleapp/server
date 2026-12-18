// Package slugs generates and validates the URL-friendly identifiers
// (slugs) of workspaces, projects and boards, so they all follow the
// same rules.
package slugs

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/gosimple/slug"
)

// MaxLength is the maximum length of a slug.
const MaxLength = 128

// suffixRoom keeps room for a "-N" suffix when a generated base is
// truncated to [MaxLength].
const suffixRoom = 8

// pattern is the shape of a valid slug: lowercase letters and digits, in
// words joined by single hyphens. Generated slugs always match it.
var pattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Valid reports whether `s` is a valid slug: lowercase letters and
// digits in words joined by single hyphens, at most [MaxLength] long.
func Valid(s string) bool {
	return len(s) <= MaxLength && pattern.MatchString(s)
}

// Base turns a name into a slug: transliterated to ASCII, lowercased,
// words joined by single hyphens, truncated to leave room for a "-N"
// suffix. A name with no usable character (e.g. only emoji) gives
// `fallback`, which must itself be a valid slug.
func Base(name, fallback string) string {
	base := slug.Make(name)
	if len(base) > MaxLength-suffixRoom {
		base = strings.TrimRight(base[:MaxLength-suffixRoom], "-")
	}
	if base == "" {
		return fallback
	}
	return base
}

// FirstFree returns `base` when it is not in `taken`, otherwise the
// first "base-N" (N from 2) that is not. `taken` only needs the slugs
// equal to `base` or starting with "base-".
func FirstFree(base string, taken []string) string {
	used := make(map[string]struct{}, len(taken))
	for _, t := range taken {
		used[t] = struct{}{}
	}
	if _, ok := used[base]; !ok {
		return base
	}
	for n := 2; ; n++ {
		candidate := base + "-" + strconv.Itoa(n)
		if _, ok := used[candidate]; !ok {
			return candidate
		}
	}
}
