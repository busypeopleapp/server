package mailing_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing"
)

func TestCompose(t *testing.T) {
	compose := func(t *testing.T, data mailing.MessageData) string {
		t.Helper()
		msg, err := mailing.Compose(mailing.Envelope{
			ID: "id@host", FromName: "BusyPeople", FromAddress: "noreply@example.com",
			To: "john.smith@example.com", Subject: "Invitation",
		}, &data)
		require.NoError(t, err)
		var b bytes.Buffer
		_, err = msg.WriteTo(&b)
		require.NoError(t, err)
		return b.String()
	}

	t.Run("an invitation to an address", func(t *testing.T) {
		got := compose(t, mailing.MessageData{
			Title:     "Ada invites you",
			LegalText: "Legal",
			Choices: []mailing.MessageDataLink{
				{Text: "Yes", Link: "https://x.test/y"},
				{Text: "No", Link: "https://x.test/n"},
			},
			Calendar: "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n",
		})
		assert.Contains(t, got, "To: \"john.smith@example.com\" <john.smith@example.com>")
		assert.Contains(t, got, "Yes: https://x.test/y")
		assert.Contains(t, got, "No: https://x.test/n")
		assert.Contains(t, got, "method=PUBLISH")
		assert.Contains(t, got, mailing.CalendarFile)
		assert.NotContains(t, got, "method=REQUEST", "apps would mail answers nobody reads")
	})

	t.Run("without a calendar, no file", func(t *testing.T) {
		got := compose(t, mailing.MessageData{
			Title: "Hello", LegalText: "Legal",
			ContactPreferences: mailing.MessageDataLink{Text: "Preferences", Link: "https://x.test/prefs"},
		})
		assert.NotContains(t, got, "text/calendar")
		assert.Contains(t, got, "Preferences: https://x.test/prefs")
	})
}
