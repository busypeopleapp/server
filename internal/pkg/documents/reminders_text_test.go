package documents_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/documents"
)

// longNote is a note set by a client without descriptions, and what it is
// split into.
type longNote struct{ name, raw, note, description string }

// longNotes are notes of more than 140 characters: the server and the
// migration split them alike.
func longNotes() []longNote {
	words := strings.TrimSpace(strings.Repeat("word ", 50))
	link := "https://example.com/" + strings.Repeat("a", 160)
	return []longNote{
		{
			"after its last sentence that fits",
			"Blog article of the day (7/29): A full terminal client: completion with real values, images and live chat. " +
				"The next one, Why Go (3 Jan), needs your reasons. Schedule: https://example.com/docs/open",
			"Blog article of the day (7/29): A full terminal client: completion with real values, images and live chat.",
			"The next one, Why Go (3 Jan), needs your reasons. Schedule: https://example.com/docs/open",
		},
		{"after its first line", "Call Bob\r\n\r\n" + words, "Call Bob", words},
		{"between two words", words, strings.TrimSpace(strings.Repeat("word ", 28)) + "…", words},
		{
			"with room for the ellipsis", strings.Repeat("a", 139) + " " + strings.Repeat("b", 20),
			strings.Repeat("a", 139) + "…", strings.Repeat("a", 139) + " " + strings.Repeat("b", 20),
		},
		{
			"not at 140 characters, without room for the ellipsis",
			"Call Bob " + strings.Repeat("a", 131) + " " + strings.Repeat("b", 20), "Call Bob…",
			"Call Bob " + strings.Repeat("a", 131) + " " + strings.Repeat("b", 20),
		},
		{"before a long link", "See " + link, "See…", "See " + link},
		{
			"not after an abbreviation",
			"Mr. " + words,
			"Mr. " + strings.TrimSpace(strings.Repeat("word ", 27)) + "…",
			"Mr. " + words,
		},
		{
			"in characters, not bytes",
			strings.Repeat("é", 138) + " à voir",
			strings.Repeat("é", 138) + "…",
			strings.Repeat("é", 138) + " à voir",
		},
		{"in a word only when it is too long alone", link, link[:139] + "…", link},
	}
}

func Test_SplitReminderNote(t *testing.T) {
	for _, tt := range longNotes() {
		t.Run(tt.name, func(t *testing.T) {
			note, description := documents.SplitReminderNote(tt.raw)
			assert.Equal(t, tt.note, note)
			assert.Equal(t, tt.description, description)
			assert.LessOrEqual(t, utf8.RuneCountInString(note), documents.MaxReminderNote)
		})
	}
	for raw, want := range map[string]string{
		"":                       "",
		" Call Bob ":             "Call Bob",
		"Call Bob\nand Ann":      "Call Bob and Ann", // short: whole, for older clients
		strings.Repeat("a", 140): strings.Repeat("a", 140),
	} {
		note, description := documents.SplitReminderNote(raw)
		assert.Equal(t, want, note)
		assert.Empty(t, description)
	}
}
