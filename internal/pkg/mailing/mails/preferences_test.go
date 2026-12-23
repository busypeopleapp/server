package mails_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_ContactPreferences(t *testing.T) {
	user, ws := testhelpers.GetTestUser(t), testhelpers.GetTestWorkspace(t)

	t.Run("the digests link to where their reader chooses them", func(t *testing.T) {
		notifications, err := mails.NotificationsDigest(t.Context(), user, ws, nil, 2, true)
		require.NoError(t, err)
		assert.Equal(t, "/preferences#emails", notifications.Data.ContactPreferences.Link)
		assert.NotEmpty(t, notifications.Data.ContactPreferences.Text)

		chats, err := mails.ChatDigest(t.Context(), user, ws, nil, 2, true)
		require.NoError(t, err)
		assert.Equal(t, "/preferences#emails", chats.Data.ContactPreferences.Link)
		assert.NotEmpty(t, chats.Data.ContactPreferences.Text)
	})

	t.Run("a mail always sent has none", func(t *testing.T) {
		msg, err := mails.PasswordAdded(t.Context(), user, types.NullIDV7{})
		require.NoError(t, err)
		assert.Empty(t, msg.Data.ContactPreferences)
	})
}
