package mails_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/testhelpers"
)

func Test_GuestPageInvitation(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	p := mails.GuestPage{
		Email: "ann@example.com", Token: "secret", Inviter: "Bob", Page: "Contract", CanApprove: true,
		ExpiresAt: time.Date(2026, time.July, 1, 19, 19, 0, 0, time.UTC), Zone: paris,
	}
	msg := mails.GuestPageInvitation(i18n.DefaultLocale, testhelpers.GetTestWorkspace(t), p)
	assert.Equal(t, "ann@example.com", msg.Address)
	assert.Equal(t, "/guest/page?locale=en_US#t=secret", msg.Data.Action.Link)
	assert.Equal(t, `Bob invites you to read "Contract"`, msg.Subject)
	assert.Contains(t, msg.Data.Lead, "approve")
	assert.Equal(t, "07/01/2026 9:19pm (Europe/Paris)", msg.Data.Facts[1].Value)
	assert.Equal(t, p.ExpiresAt, msg.Expiration, "not sent once it is too late")
	assert.Empty(t, msg.Data.ContactPreferences.Link)

	p.Page, p.CanApprove = "", false
	msg = mails.GuestPageInvitation(i18n.DefaultLocale, testhelpers.GetTestWorkspace(t), p)
	assert.Equal(t, "Untitled", msg.Data.Title)
	assert.NotContains(t, msg.Data.Lead, "approve")
}
