package mails_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/testhelpers"
)

func Test_GuestCode(t *testing.T) {
	expires := time.Now().Add(guests.CodeLifetime)
	msg := mails.GuestCode(i18n.DefaultLocale, testhelpers.GetTestWorkspace(t), mails.GuestCodeData{
		Email: "ann@example.com", Code: "012345", ExpiresAt: expires,
	})
	assert.Equal(t, "ann@example.com", msg.Address)
	assert.Equal(t, "012345", msg.Data.Title)
	assert.NotContains(t, msg.Subject, "012345", "subjects show on locked screens")
	assert.NotContains(t, msg.Data.PreviewText, "012345")
	assert.Nil(t, msg.Data.Action)
	assert.Equal(t, expires, msg.Expiration)
	assert.Contains(t, msg.Data.Lead, "10 minutes")
	assert.Equal(t, 10*time.Minute, guests.CodeLifetime, "the mail tells it")
}
