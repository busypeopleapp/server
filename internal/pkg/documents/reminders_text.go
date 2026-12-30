package documents

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of the text of the reminders members set, in characters.
const (
	// MaxReminderNote is the longest note of a reminder: its title, on one
	// line.
	MaxReminderNote = 140
	// MaxReminderDescription is the longest description of a reminder.
	MaxReminderDescription = 4000
	// MaxUnsplitReminderNote is the longest note taken without a
	// description, from the clients made before it: it is split, see
	// [SplitReminderNote].
	MaxUnsplitReminderNote = 1000
	// maxReminderExcerpt is how much of the description a notification
	// holds.
	maxReminderExcerpt = 200
	// minReminderSentence is the shortest sentence a note is split after:
	// "Hi." or "Mr." say nothing of the reminder.
	minReminderSentence = 20
)

// ellipsis ends a text that was cut.
const ellipsis = "…"

// SplitReminderNote makes a note of [MaxReminderNote] characters at most,
// and a description, returned in this order, of a note set without one. A short note stays whole, on
// one line. A longer one ends with its first line, else its last sentence
// that fits, the rest being the description; else it is cut between two
// words, with an ellipsis, and the description is the whole text. Only a
// first word too long by itself is cut. The migration adding the
// descriptions does the same.
func SplitReminderNote(raw string) (string, string) {
	whole := cleanReminderDescription(raw)
	line := cleanReminderNote(whole)
	if utf8.RuneCountInString(line) <= MaxReminderNote {
		return line, ""
	}
	if first, rest, ok := strings.Cut(whole, "\n"); ok {
		if first = cleanReminderNote(first); utf8.RuneCountInString(first) <= MaxReminderNote {
			return first, strings.TrimSpace(rest)
		}
	}
	runes := []rune(line)
	for end := MaxReminderNote; end >= minReminderSentence; end-- {
		if runes[end] == ' ' && strings.ContainsRune(".!?", runes[end-1]) {
			return string(runes[:end]), string(runes[end+1:])
		}
	}
	return CutWords(line, MaxReminderNote), whole
}

// CutWords cuts a text to `limit` characters at most, between two words and
// with an ellipsis, which counts. Only a first word too long is cut.
func CutWords(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	end := limit - 1
	for at := end; at > 0; at-- {
		if unicode.IsSpace(runes[at]) {
			end = at
			break
		}
	}
	return strings.TrimRight(string(runes[:end]), " \t\n.,;:!?-") + ellipsis
}

// cleanReminderNote puts a note on one line.
func cleanReminderNote(note string) string {
	return strings.Join(strings.Fields(note), " ")
}

// cleanReminderDescription drops the spaces around a description, and its
// carriage returns: its lines end with "\n".
func cleanReminderDescription(description string) string {
	return strings.TrimSpace(strings.ReplaceAll(description, "\r\n", "\n"))
}

// reminderExcerpt is the start of a description.
func reminderExcerpt(description string) string {
	return CutWords(description, maxReminderExcerpt)
}

// emailExcerpt puts an excerpt on one line, for an email.
func emailExcerpt(excerpt string) string {
	return strings.Join(strings.Fields(excerpt), " ")
}
