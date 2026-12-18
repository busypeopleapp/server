package auth_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func expectGetOneTimeTokenSettings(m *mocks) {
	m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
		Return("mysecret", nil).Once()
	m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
		Return(time.Hour, nil).Once()
}

func expectCreateOTT(m *mocks, userID types.IDV7, tokenID types.IDV7) {
	m.write.ExpectQuery("-- name: InsertOTT").
		WithArgs(userID, "test", testhelpers.PgxMockAnyTime{}).
		WillReturnRows(
			m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
				AddRow(
					tokenID, "test", time.Now(), time.Now().Add(time.Hour), pgtype.Timestamptz{}, userID,
				),
		).Times(1)
}

func Test_I_GetOneTimeToken(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		expectGetOneTimeTokenSettings(m)
		expectCreateOTT(m, user.ID(), tokenID)

		tok, expiry, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)
		assert.NotEmpty(t, tok)
		assert.False(t, expiry.IsZero())
	})

	t.Run("empty usage", func(t *testing.T) {
		i, _ := getInstance(t)
		user := testhelpers.GetTestUser(t)

		tok, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "")
		require.Error(t, err)
		require.ErrorContains(t, err, "usage must be")
		assert.Empty(t, tok)
	})

	t.Run("failed to get secret", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("", assert.AnError).Once()

		tok, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get OTT secret")
		assert.Empty(t, tok)
	})

	t.Run("failed to get duration", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Once()
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Duration(0), assert.AnError).Once()

		tok, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get OTT duration")
		assert.Empty(t, tok)
	})

	t.Run("failed to insert in db", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)

		expectGetOneTimeTokenSettings(m)

		m.write.ExpectQuery("-- name: InsertOTT").
			WithArgs(user.ID(), "test", testhelpers.PgxMockAnyTime{}).
			WillReturnError(assert.AnError)

		tok, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.ErrorIs(t, err, db.ErrDB)
		assert.Empty(t, tok)
	})
}

func Test_I_GetValidOneTimeToken(t *testing.T) {
	t.Run("reuses the valid token", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()
		expires := time.Now().Add(time.Hour).Truncate(time.Second)

		// The reused token is the one created earlier for the same row.
		expectGetOneTimeTokenSettings(m)
		expectCreateOTT(m, user.ID(), tokenID)
		first, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		m.read.ExpectQuery("-- name: SelectValidOTT").
			WithArgs(user.ID(), "test").
			WillReturnRows(
				m.read.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(tokenID, "test", time.Now(), expires, pgtype.Timestamptz{}, user.ID()),
			)
		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Once()

		tok, expiry, err := i.GetValidOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)
		assert.Equal(t, first, tok)
		assert.Equal(t, expires, expiry)
	})

	t.Run("creates one when there is none", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)

		m.read.ExpectQuery("-- name: SelectValidOTT").
			WithArgs(user.ID(), "test").
			WillReturnError(pgx.ErrNoRows)
		expectGetOneTimeTokenSettings(m)
		expectCreateOTT(m, user.ID(), types.NewIDV7Random())

		tok, _, err := i.GetValidOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)
		assert.NotEmpty(t, tok)
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)

		m.read.ExpectQuery("-- name: SelectValidOTT").
			WithArgs(user.ID(), "test").
			WillReturnError(assert.AnError)

		_, _, err := i.GetValidOneTimeToken(t.Context(), user.ID(), "test")
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_I_ParseOneTimeToken(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnRows(
				m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(
						tokenID, "test", time.Now(), time.Now().Add(time.Hour), pgtype.Timestamptz{}, user.ID(),
					),
			).Times(1)

		m.users.EXPECT().Get(mock.Anything, user.ID()).Return(user, nil).Once()

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", false)
		require.NoError(t, err)
		assert.Equal(t, user.ID().String(), gotUsr.ID().String())
	})

	t.Run("happy path withSetUsed", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnRows(
				m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(
						tokenID, "test", time.Now(), time.Now().Add(time.Hour), pgtype.Timestamptz{}, user.ID(),
					),
			).Times(1)

		m.write.ExpectExec("-- name: UpdateOTTUsed").
			WithArgs(tokenID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)

		m.users.EXPECT().Get(mock.Anything, user.ID()).Return(user, nil).Once()

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", true)
		require.NoError(t, err)
		assert.Equal(t, user.ID().String(), gotUsr.ID().String())
	})

	t.Run("failed to get secret", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("", assert.AnError).Once()

		gotUsr, err := i.ParseOneTimeToken(t.Context(), "", "test", false)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get OTT secret")
		assert.Nil(t, gotUsr)
	})

	t.Run("invalid token", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Once()

		gotUsr, err := i.ParseOneTimeToken(t.Context(), "", "test", false)
		require.ErrorIs(t, err, auth.ErrInvalidOneTimeToken)
		assert.Nil(t, gotUsr)
	})

	t.Run("invalid base64", func(t *testing.T) {
		i, m := getInstance(t)

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Once()

		gotUsr, err := i.ParseOneTimeToken(t.Context(), "not-valid-base64!!!", "test", false)
		require.ErrorIs(t, err, auth.ErrInvalidOneTimeToken)
		assert.Nil(t, gotUsr)
	})

	t.Run("expired token", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnRows(
				m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(
						tokenID, "test", time.Now(), time.Now().Add(-time.Hour), pgtype.Timestamptz{}, user.ID(),
					),
			).Times(1)

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", false)
		require.ErrorIs(t, err, auth.ErrExpiredOneTimeToken)
		assert.Nil(t, gotUsr)
	})

	t.Run("used token", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnRows(
				m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(
						tokenID, "test", time.Now(), time.Now().Add(time.Hour), time.Now(), user.ID(),
					),
			).Times(1)

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", false)
		require.ErrorIs(t, err, auth.ErrUsedOneTimeToken)
		assert.Nil(t, gotUsr)
	})

	t.Run("deleted/no such ott", func(t *testing.T) {
		i, m := getInstance(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		user := testhelpers.GetTestUser(t)
		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnError(db.ErrNoRows)

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", false)
		require.ErrorIs(t, err, auth.ErrExpiredOneTimeToken)
		assert.Nil(t, gotUsr)
	})

	t.Run("wrong usage", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnRows(
				m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(
						tokenID, "test", time.Now(), time.Now().Add(time.Hour), pgtype.Timestamptz{}, user.ID(),
					),
			).Times(1)

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "other-usage", false)
		require.ErrorIs(t, err, auth.ErrUsageOneTimeToken)
		assert.Nil(t, gotUsr)
	})

	t.Run("db error while reading ott", func(t *testing.T) {
		i, m := getInstance(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		user := testhelpers.GetTestUser(t)
		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnError(assert.AnError)

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", false)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, gotUsr)
	})

	t.Run("db error while setting ott used", func(t *testing.T) {
		i, m := getInstance(t)
		user := testhelpers.GetTestUser(t)
		tokenID := types.NewIDV7Random()

		m.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenSecret).
			Return("mysecret", nil).Times(2)
		m.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsOneTimeTokenDuration).
			Return(time.Hour, nil).Once()

		expectCreateOTT(m, user.ID(), tokenID)

		m.read.ExpectQuery("-- name: SelectOTT").
			WithArgs(tokenID).
			WillReturnRows(
				m.write.NewRows([]string{"id", "usage", "created_at", "expires_at", "used_at", "user"}).
					AddRow(
						tokenID, "test", time.Now(), time.Now().Add(time.Hour), pgtype.Timestamptz{}, user.ID(),
					),
			).Times(1)

		m.write.ExpectExec("-- name: UpdateOTTUsed").
			WithArgs(tokenID).
			Times(1).
			WillReturnError(assert.AnError)

		valid, _, err := i.GetOneTimeToken(t.Context(), user.ID(), "test")
		require.NoError(t, err)

		gotUsr, err := i.ParseOneTimeToken(t.Context(), valid, "test", true)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, gotUsr)
	})
}
