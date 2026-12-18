package mails_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/testhelpers"
)

func Test_CalendarExternalEvent(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)
	event := mails.CalendarMailEvent{Title: "Review", Organizer: "Ann", When: "Tuesday", Location: "Room 4"}

	msg, err := mails.CalendarExternalEvent(i18n.DefaultLocale, ws, mails.CalendarInvited, "john@example.com",
		"secret", "BEGIN:VCALENDAR", event)
	require.NoError(t, err)
	assert.Equal(t, "john@example.com", msg.Address)
	assert.True(t, msg.Recipient.Zero(), "no account")
	assert.Equal(t, "BEGIN:VCALENDAR", msg.Data.Calendar)
	assert.Empty(t, msg.Data.ContactPreferences.Link, "nothing to set without an account")
	assert.Nil(t, msg.Data.Action)
	var links []string
	for _, c := range msg.Data.Choices {
		links = append(links, c.Link)
	}
	assert.Equal(t, []string{
		"/guest/event?locale=en_US#t=secret&a=yes",
		"/guest/event?locale=en_US#t=secret&a=maybe",
		"/guest/event?locale=en_US#t=secret&a=no",
	}, links)

	msg, err = mails.CalendarExternalEvent(i18n.DefaultLocale, ws, mails.CalendarCancelled, "john@example.com",
		"", "BEGIN:VCALENDAR", event)
	require.NoError(t, err)
	assert.Empty(t, msg.Data.Choices, "nothing left to answer")
	assert.Contains(t, msg.Subject, "Cancelled")

	_, err = mails.CalendarExternalEvent(
		i18n.DefaultLocale,
		ws,
		mails.CalendarMailKind(9),
		"john@example.com",
		"",
		"",
		event,
	)
	require.Error(t, err)
}
