// Package emoji validates the emoji of reactions, so chat messages and
// comments accept the same ones.
package emoji

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxReactions is the number of distinct emoji an item (a chat message, a
// comment) can have as reactions.
const MaxReactions = 50

// maxRunes bounds an emoji sequence (flags, families, skin tones).
const maxRunes = 16

// shortcodePattern is the form of a custom emoji shortcode, without its
// colons.
var shortcodePattern = regexp.MustCompile(`^[a-z0-9_-]{2,32}$`)

// Valid tells whether a string is exactly one Unicode emoji: a pictograph,
// a flag or a keycap, with its modifiers, skin tone, variation selectors
// and tags, or several joined by zero width joiners (a family). Two emoji
// side by side are not one; shortcodes (`:smile:`) are not emoji.
func Valid(s string) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxRunes {
		return false
	}
	keycap := strings.ContainsRune(s, 0x20E3)
	emojis, indicators, joined := 0, 0, false
	for j, r := range s {
		switch {
		case isRegionalIndicator(r):
			// A flag is a pair of regional indicators.
			if indicators%2 == 0 && !joined {
				emojis++
			}
			indicators++
		case isSkinTone(r) && j > 0:
			// It colors the emoji before it.
		case isPictograph(r), keycap && (r >= '0' && r <= '9' || r == '#' || r == '*'):
			if !joined {
				emojis++
			}
		case isModifier(r):
			if j == 0 {
				return false
			}
		default:
			return false
		}
		joined = r == 0x200D
	}
	return emojis == 1 && !joined && indicators%2 == 0
}

// ValidShortcode tells whether a string has the form of a custom emoji
// shortcode, without its colons: 2 to 32 lowercase letters, digits, `_`
// or `-`.
func ValidShortcode(s string) bool {
	return shortcodePattern.MatchString(s)
}

// Custom tells whether a reaction names a custom emoji, `:shortcode:`, and
// returns its shortcode. Whether the workspace has such an emoji is for
// the caller to check.
func Custom(s string) (string, bool) {
	shortcode, ok := strings.CutPrefix(s, ":")
	if !ok {
		return "", false
	}
	shortcode, ok = strings.CutSuffix(shortcode, ":")
	if !ok || !ValidShortcode(shortcode) {
		return "", false
	}
	return shortcode, true
}

// CustomReaction is the reaction of a custom emoji: its shortcode between
// colons.
func CustomReaction(shortcode string) string {
	return ":" + shortcode + ":"
}

// isPictograph tells whether a rune is an emoji pictograph, a regional
// indicator or a skin tone.
func isPictograph(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF, // pictographs, emoticons, transport, flags, skin tones
		r >= 0x2600 && r <= 0x27BF, // miscellaneous symbols, dingbats
		r >= 0x2300 && r <= 0x23FF, // technical (watch, hourglass)
		r >= 0x2B00 && r <= 0x2BFF, // arrows and stars
		r >= 0x2190 && r <= 0x21FF, // arrows
		r >= 0x2900 && r <= 0x297F, // supplemental arrows
		r >= 0x25A0 && r <= 0x25FF: // geometric shapes
		return true
	}
	switch r {
	case 0x00A9, 0x00AE, 0x203C, 0x2049, 0x2122, 0x2139, 0x24C2, 0x3030, 0x303D, 0x3297, 0x3299:
		return true
	}
	return false
}

// isRegionalIndicator tells whether a rune is a regional indicator, half
// of a flag.
func isRegionalIndicator(r rune) bool {
	return r >= 0x1F1E6 && r <= 0x1F1FF
}

// isSkinTone tells whether a rune is a skin tone modifier.
func isSkinTone(r rune) bool {
	return r >= 0x1F3FB && r <= 0x1F3FF
}

// isModifier tells whether a rune only modifies the emoji before it.
func isModifier(r rune) bool {
	return r == 0x200D || // zero width joiner
		r == 0xFE0F || r == 0xFE0E || // variation selectors
		r == 0x20E3 || // keycap
		(r >= 0xE0020 && r <= 0xE007F) // tags (subdivision flags)
}
