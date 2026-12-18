package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
)

func TestInstance_EnsureSFUSecret(t *testing.T) {
	expectLock := func(m *mocks, locked bool) {
		m.write.ExpectBegin()
		m.write.ExpectQuery("pg_try_advisory_xact_lock").WithArgs("chats.sfu_secret").
			WillReturnRows(m.write.NewRows([]string{"locked"}).AddRow(locked))
	}

	t.Run("an empty secret gets a random one", func(t *testing.T) {
		i, m := getInstance(t)
		expectLock(m, true)
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, chats.SettingsCallSFUSecret, true).
			Return("", nil).Once()
		var secrets []string
		m.settings.On("Set", mock.Anything, chats.SettingsCategory, chats.SettingsCallSFUSecret, mock.Anything).
			Run(func(a mock.Arguments) { secrets = append(secrets, a.String(3)) }).
			Return(nil).Once()
		m.write.ExpectCommit()
		require.NoError(t, i.EnsureSFUSecret(t.Context()))
		require.Len(t, secrets, 1)
		assert.Len(t, secrets[0], 43) // 32 bytes, base64url
	})

	t.Run("a set secret is kept", func(t *testing.T) {
		i, m := getInstance(t)
		expectLock(m, true)
		m.settings.On("GetString", mock.Anything, chats.SettingsCategory, chats.SettingsCallSFUSecret, true).
			Return("kept", nil).Once()
		m.write.ExpectCommit()
		require.NoError(t, i.EnsureSFUSecret(t.Context()))
	})

	t.Run("another instance generating it is left alone", func(t *testing.T) {
		i, m := getInstance(t)
		expectLock(m, false)
		m.write.ExpectRollback()
		require.NoError(t, i.EnsureSFUSecret(t.Context()))
	})
}
