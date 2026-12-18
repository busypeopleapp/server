package mails_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/testhelpers"
)

func Test_GuestCallInvitation(t *testing.T) {
	c := mails.GuestCall{
		Email: "ann@example.com", Token: "secret", Inviter: "Bob", ExpiresAt: time.Now().Add(time.Hour),
	}
	msg := mails.GuestCallInvitation(i18n.DefaultLocale, testhelpers.GetTestWorkspace(t), c)
	assert.Equal(t, "ann@example.com", msg.Address)
	assert.Equal(t, "/guest/call?locale=en_US#t=secret", msg.Data.Action.Link)
	assert.Equal(t, "Bob invites you to a call", msg.Subject)
	assert.Equal(t, c.ExpiresAt, msg.Expiration, "not sent once the call is over")
	assert.Empty(t, msg.Data.ContactPreferences.Link)
}

func Test_GuestEventCallInvitation(t *testing.T) {
	c := mails.GuestEventCall{
		Email: "ann@example.com", Token: "secret", Inviter: "Bob", Title: "Review", When: "tomorrow", Repeats: true,
	}
	msg := mails.GuestEventCallInvitation(i18n.DefaultLocale, testhelpers.GetTestWorkspace(t), c)
	assert.Equal(t, "ann@example.com", msg.Address)
	assert.Equal(t, "/guest/call?locale=en_US#t=secret", msg.Data.Action.Link)
	assert.Equal(t, `Bob invites you to the call of "Review".`, msg.Data.Lead)
	assert.Len(t, msg.Data.Lines, 1)
	assert.Empty(t, msg.Data.ContactPreferences.Link)
}
