// Package templates holds the mail templates
package templates

import (
	"embed"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Logo is the file of the logo, embedded in every mail: the HTML shows it
// as `cid:busypeople-logo.png`.
const Logo = "busypeople-logo.png"

// FS holds the emails template FS
//
//go:embed text.tpl html.tpl busypeople-logo.png
var FS embed.FS

// Stressed is a sentence cut around the part to stress.
type Stressed struct {
	Before, Subject, After string
}

// Funcs are the functions the templates use.
func Funcs() map[string]any {
	return map[string]any{
		"stress": Stress,
		"dot":    Dot,
	}
}

// Stress cuts `text` around the last `subject` in it that stands as a
// whole (not inside a word: "Test" is not stressed in "Testeuse"); all
// of it is Before when the subject is empty or not in it that way. The
// last one: a sentence names its actor before what it is about.
func Stress(text, subject string) Stressed {
	if subject == "" {
		return Stressed{Before: text}
	}
	for end := len(text); end > 0; {
		at := strings.LastIndex(text[:end], subject)
		if at < 0 {
			break
		}
		after := at + len(subject)
		if !wordRuneBefore(text, at) && !wordRuneAt(text, after) {
			return Stressed{Before: text[:at], Subject: subject, After: text[after:]}
		}
		end = at + len(subject) - 1
	}
	return Stressed{Before: text}
}

// Dot is the marker color of a kind of row.
func Dot(kind string) string {
	switch kind {
	case "task", "mention":
		return "#0872b9"
	case "review":
		return "#d97706"
	case "event":
		return "#7c3aed"
	case "reminder":
		return "#16a34a"
	case "message":
		return "#0e7490"
	default:
		return "#9ca3af"
	}
}

// wordRuneBefore tells whether the rune ending at byte `i` of `s` is a
// letter or a digit.
func wordRuneBefore(s string, i int) bool {
	if i <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// wordRuneAt tells whether the rune starting at byte `i` of `s` is a
// letter or a digit.
func wordRuneAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
