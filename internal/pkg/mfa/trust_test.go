package mfa_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_TrustBrowser(t *testing.T) {
	t.Run("gives a device token for the workspace's trust days", func(t *testing.T) {
		i, m := getInstance(t)
		user, ws := types.NewIDV7Random(), types.NewIDV7Random()
		created := time.Now()

		trustDays(m, ws, 7)
		m.write.ExpectQuery("-- name: InsertTrustedBrowser").
			WithArgs(user, ws, pgxmock.AnyArg(), "Firefox").
			WillReturnRows(pgxmock.NewRows(browserColumns).
				AddRow(types.NewIDV7Random(), user, ws, "hash", "Firefox", created, created))

		device, err := i.TrustBrowser(t.Context(), user, ws, "Firefox")
		require.NoError(t, err)
		assert.NotEmpty(t, device.Token)
		assert.Equal(t, created.Add(7*24*time.Hour), device.Expires)
	})

	t.Run("trusts nothing in a workspace that turned trust off", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewIDV7Random()

		trustDays(m, ws, 0)
		device, err := i.TrustBrowser(t.Context(), types.NewIDV7Random(), ws, "Firefox")
		require.NoError(t, err)
		assert.Empty(t, device.Token)
	})
}

func TestInstance_UseTrustedBrowser(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	row := func(owner, workspace types.IDV7, created time.Time) *pgxmock.Rows {
		return pgxmock.NewRows(browserColumns).
			AddRow(types.NewIDV7Random(), owner, workspace, "hash", "Firefox", created, created)
	}

	t.Run("a token still trusted is replaced by a new one", func(t *testing.T) {
		i, m := getInstance(t)
		created := time.Now().Add(-24 * time.Hour)

		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(row(user, ws, created))
		trustDays(m, ws, 7)
		m.write.ExpectExec("-- name: RotateTrustedBrowser").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), "hash").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		device, ok, err := i.UseTrustedBrowser(t.Context(), "token", user, ws)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.NotEqual(t, "token", device.Token)
		assert.Equal(t, created.Add(7*24*time.Hour), device.Expires)
	})

	t.Run("a token used at the same time elsewhere is not trusted", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(row(user, ws, time.Now()))
		trustDays(m, ws, 7)
		m.write.ExpectExec("-- name: RotateTrustedBrowser").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), "hash").
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		_, ok, err := i.UseTrustedBrowser(t.Context(), "token", user, ws)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("an expired token is not trusted", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(row(user, ws, time.Now().Add(-8*24*time.Hour)))
		trustDays(m, ws, 7)

		_, ok, err := i.UseTrustedBrowser(t.Context(), "token", user, ws)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("a token of another user or workspace is not trusted", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(row(user, types.NewIDV7Random(), time.Now()))
		_, ok, err := i.UseTrustedBrowser(t.Context(), "token", user, ws)
		require.NoError(t, err)
		assert.False(t, ok)

		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnRows(row(types.NewIDV7Random(), ws, time.Now()))
		_, ok, err = i.UseTrustedBrowser(t.Context(), "token", user, ws)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("an unknown token or none is not trusted", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectTrustedBrowserByToken").WithArgs(pgxmock.AnyArg()).
			WillReturnError(db.ErrNoRows)
		_, ok, err := i.UseTrustedBrowser(t.Context(), "token", user, ws)
		require.NoError(t, err)
		assert.False(t, ok)

		_, ok, err = i.UseTrustedBrowser(t.Context(), "", user, ws)
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestInstance_DeleteTrustedBrowser(t *testing.T) {
	t.Run("a browser of someone else is not found", func(t *testing.T) {
		i, m := getInstance(t)
		user, id := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectExec("-- name: DeleteTrustedBrowser").WithArgs(id, user).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		require.ErrorIs(t, i.DeleteTrustedBrowser(t.Context(), user, id), mfa.ErrNoSuchBrowser)
	})
}

func TestInstance_TrustDays(t *testing.T) {
	t.Run("fails when the setting cannot be read", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewIDV7Random()

		m.wsSettings.On("Int", mock.Anything, ws, mfa.WorkspaceTrustDays).Return(int64(0), errors.New("boom")).Once()
		_, err := i.TrustDays(t.Context(), ws)
		require.Error(t, err)
	})
}

// trustDays makes the workspace trust browsers for days.
func trustDays(m *mocks, ws types.IDV7, days int64) {
	m.wsSettings.On("Int", mock.Anything, ws, mfa.WorkspaceTrustDays).Return(days, nil).Once()
}
