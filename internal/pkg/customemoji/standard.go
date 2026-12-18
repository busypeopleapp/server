package customemoji

import (
	"strings"
	"sync"

	_ "embed" // The standard shortcodes.
)

// StandardShortcode tells whether a shortcode, without its colons, is the
// shortcode of a standard emoji, which no custom emoji can take.
func StandardShortcode(shortcode string) bool {
	_, ok := standardShortcodes()[shortcode]
	return ok
}

// standardShortcodesFile is written by scripts/update_standard_emoji_shortcodes:
// one shortcode per line, after comment lines starting with `#`.
//
//go:embed standard_shortcodes.txt
var standardShortcodesFile string

// standardShortcodes is the set of standard shortcodes, read once.
var standardShortcodes = sync.OnceValue(func() map[string]struct{} {
	set := make(map[string]struct{}, 2048)
	for line := range strings.Lines(standardShortcodesFile) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		set[line] = struct{}{}
	}
	return set
})
