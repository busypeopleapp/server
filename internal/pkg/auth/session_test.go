package auth_test

import (
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_I_CreateSession(t *testing.T) {
	t.Run("happy path admin", func(t *testing.T) {
		i, mocks := getInstance(t)
		user := testhelpers.GetTestUser(t)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthShortSessionsDuration).
			Return(time.Hour, nil).Once()
		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()

		mocks.write.ExpectQuery("-- name: InsertSession").
			WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: time.Hour}, false, types.NullIDV7{}, "password", false, pgtype.Text{}, "unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, testhelpers.PgxMockTimeInRange{Range: time.Minute}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						types.NewIDV7Random(),
						user.ID(),
						time.Now(),
						time.Now(),
						time.Now().
							Add(time.Hour),
						false, types.NullIDV7{}, "password", false, pgtype.Text{}, time.Now(),
					)...),
			).
			Times(1)

		mocks.write.ExpectQuery("-- name: InsertSession").
			WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: 24 * time.Hour}, true, types.NullIDV7{}, "password", false, pgtype.Text{}, "unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, testhelpers.PgxMockTimeInRange{Range: time.Minute}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						types.NewIDV7Random(),
						user.ID(),
						time.Now(),
						time.Now(),
						time.Now().
							Add(24*time.Hour),
						false, types.NullIDV7{}, "password", false, pgtype.Text{}, time.Now(),
					)...),
			).
			Times(1)

		mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything).
			Return(types.NewIDV7Random(), nil).Twice()
		created := testhelpers.WatchMetric(t, "bp_auth_sessions_created_total")
		sess, err := i.CreateSession(
			t.Context(),
			auth.CreateSessionParams{User: user, Long: false, Workspace: types.NullIDV7{}, Method: auth.MethodPassword},
		)
		require.NoError(t, err)
		created(1)
		assert.NotNil(t, sess)
		assert.Equal(t, user.ID(), sess.User)
		assert.False(t, sess.Long)
		assert.WithinDuration(t, sess.Expiration, time.Now().Add(time.Hour), time.Second)
		assert.False(t, sess.Workspace.Valid)

		sess, err = i.CreateSession(
			t.Context(),
			auth.CreateSessionParams{User: user, Long: true, Workspace: types.NullIDV7{}, Method: auth.MethodPassword},
		)
		require.NoError(t, err)
		assert.NotNil(t, sess)
		assert.Equal(t, user.ID(), sess.User)
		assert.False(t, sess.Long)
		assert.WithinDuration(t, sess.Expiration, time.Now().Add(24*time.Hour), time.Second)
		assert.False(t, sess.Workspace.Valid)
	})

	t.Run("happy path workspace", func(t *testing.T) {
		workspaceID := types.NewIDV7Random()
		workspaceIDDB := types.NullIDV7{IDV7: workspaceID, Valid: true}
		i, mocks := getInstance(t)
		user := testhelpers.GetTestUser(t)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthShortSessionsDuration).
			Return(time.Hour, nil).Once()
		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()

		mocks.write.ExpectQuery("-- name: InsertSession").
			WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: time.Hour}, false, workspaceIDDB, "password", false, pgtype.Text{}, "unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, testhelpers.PgxMockTimeInRange{Range: time.Minute}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						types.NewIDV7Random(),
						user.ID(),
						time.Now(),
						time.Now(),
						time.Now().Add(time.Hour), false, workspaceIDDB, "password", false, pgtype.Text{}, time.Now(),
					)...),
			).
			Times(1)

		mocks.write.ExpectQuery("-- name: InsertSession").
			WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: 24 * time.Hour}, true, workspaceIDDB, "password", false, pgtype.Text{}, "unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, testhelpers.PgxMockTimeInRange{Range: time.Minute}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						types.NewIDV7Random(),
						user.ID(),
						time.Now(),
						time.Now(),
						time.Now().
							Add(24*time.Hour),
						false, workspaceIDDB, "password", false, pgtype.Text{}, time.Now(),
					)...),
			).
			Times(1)
		mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything).
			Return(types.NewIDV7Random(), nil).Twice()

		sess, err := i.CreateSession(
			t.Context(),
			auth.CreateSessionParams{User: user, Long: false, Workspace: workspaceIDDB, Method: auth.MethodPassword},
		)
		require.NoError(t, err)
		assert.NotNil(t, sess)
		assert.Equal(t, user.ID(), sess.User)
		assert.False(t, sess.Long)
		assert.WithinDuration(t, sess.Expiration, time.Now().Add(time.Hour), time.Second)
		assert.Equal(t, workspaceIDDB, sess.Workspace)

		sess, err = i.CreateSession(
			t.Context(),
			auth.CreateSessionParams{User: user, Long: true, Workspace: workspaceIDDB, Method: auth.MethodPassword},
		)
		require.NoError(t, err)
		assert.NotNil(t, sess)
		assert.Equal(t, user.ID(), sess.User)
		assert.False(t, sess.Long)
		assert.WithinDuration(t, sess.Expiration, time.Now().Add(24*time.Hour), time.Second)
		assert.Equal(t, workspaceIDDB, sess.Workspace)
	})

	t.Run("error getting duration", func(t *testing.T) {
		i, mocks := getInstance(t)
		user := testhelpers.GetTestUser(t)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthShortSessionsDuration).
			Return(time.Duration(0), assert.AnError).Once()

		sess, err := i.CreateSession(
			t.Context(),
			auth.CreateSessionParams{User: user, Long: false, Workspace: types.NullIDV7{}, Method: auth.MethodPassword},
		)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get session duration")
		assert.Nil(t, sess)
	})

	t.Run("failed to insert session in db", func(t *testing.T) {
		i, mocks := getInstance(t)
		user := testhelpers.GetTestUser(t)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthShortSessionsDuration).
			Return(time.Hour, nil).Once()

		mocks.write.ExpectQuery("-- name: InsertSession").
			WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: time.Hour}, false, types.NullIDV7{}, "password", false, pgtype.Text{}, "unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, testhelpers.PgxMockTimeInRange{Range: time.Minute}, pgtype.Text{}).
			Times(1).
			WillReturnError(assert.AnError)

		sess, err := i.CreateSession(
			t.Context(),
			auth.CreateSessionParams{User: user, Long: false, Workspace: types.NullIDV7{}, Method: auth.MethodPassword},
		)
		require.ErrorIs(t, err, assert.AnError)
		assert.Nil(t, sess)
	})
}

func Test_I_CreateSession_AuthenticatedAt(t *testing.T) {
	i, mocks := getInstance(t)
	user := testhelpers.GetTestUser(t)
	confirmed := time.Now().Add(-10 * time.Minute)

	mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
		Return(24*time.Hour, nil).Once()
	mocks.write.ExpectQuery("-- name: InsertSession").
		WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: 24 * time.Hour}, true, types.NullIDV7{}, "google", true, pgtype.Text{}, "unknown", pgtype.Text{}, "", (*netip.Addr)(nil), pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, confirmed, pgtype.Text{}).
		WillReturnRows(mocks.write.NewRows(testhelpers.SessionColumns).AddRow(testhelpers.SessionRow(
			types.NewIDV7Random(), user.ID(), time.Now(), time.Now(), time.Now().Add(24*time.Hour), true,
			types.NullIDV7{}, "google", true, pgtype.Text{}, confirmed,
		)...))
	mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything).
		Return(types.NewIDV7Random(), nil).Once()

	sess, err := i.CreateSession(t.Context(), auth.CreateSessionParams{
		User: user, Long: true, Method: "google", MFA: true, AuthenticatedAt: confirmed,
	})
	require.NoError(t, err)
	assert.Equal(t, confirmed, sess.AuthenticatedAt)
}

func Test_I_RefreshSession(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()
		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSession").
			WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						sess.ID,
						types.NewIDV7Random(),
						time.Now(),
						time.Now(),
						time.Now().Add(24*time.Hour),
						false,
						types.NullIDV7{},
						"password",
						false,
						pgtype.Text{},
						time.Now(),
					)...),
			).
			Times(1)
		mocks.write.ExpectCommit()

		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String())).Return(nil).Once()
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String()), mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(nil).
			Run(func(args mock.Arguments) {
				fn := args.Get(4).(cachestore.OnceFn)
				v, err := fn(t.Context())
				require.NoError(t, err)
				got := v.(*repository.Session)
				dest := args.Get(2).(**repository.Session)
				*dest = got
			}).
			Once()
		testhelpers.ExpectGetSessionByID(t, mocks.read, sess.ID)

		refreshed := testhelpers.WatchMetric(t, "bp_auth_sessions_refreshed_total")
		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.NoError(t, err)
		refreshed(1)
		assert.NotEmpty(t, tok)
		assert.NotNil(t, gotSess)
	})

	t.Run("happy path with a tx", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()
		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSession").
			WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						sess.ID,
						types.NewIDV7Random(),
						time.Now(),
						time.Now(),
						time.Now().Add(24*time.Hour),
						false,
						types.NullIDV7{},
						"password",
						false,
						pgtype.Text{},
						time.Now(),
					)...),
			).
			Times(1)

		tx, err := mocks.write.Begin(t.Context())
		require.NoError(t, err)

		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String())).Return(nil).Once()
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String()), mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(nil).
			Run(func(args mock.Arguments) {
				fn := args.Get(4).(cachestore.OnceFn)
				v, errFn := fn(t.Context())
				require.NoError(t, errFn)
				got := v.(*repository.Session)
				dest := args.Get(2).(**repository.Session)
				*dest = got
			}).
			Once()
		testhelpers.ExpectGetSessionByID(t, mocks.read, sess.ID)

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "", tx)
		require.NoError(t, err)
		assert.NotEmpty(t, tok)
		assert.NotNil(t, gotSess)
	})

	t.Run("failed to begin transaction", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.write.ExpectBegin().WillReturnError(assert.AnError)

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, tok)
		assert.Nil(t, gotSess)
	})

	t.Run("failed to get session duration", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(time.Duration(0), assert.AnError).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectRollback()

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, tok)
		assert.Nil(t, gotSess)
	})

	t.Run("failed to update session", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSession").
			WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, pgtype.Text{}).
			Times(1).WillReturnError(assert.AnError)
		mocks.write.ExpectRollback()

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, tok)
		assert.Nil(t, gotSess)
	})

	t.Run("failed to update cache", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()
		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSession").
			WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						sess.ID,
						types.NewIDV7Random(),
						time.Now(),
						time.Now(),
						time.Now().Add(24*time.Hour),
						false,
						types.NullIDV7{},
						"password",
						false,
						pgtype.Text{},
						time.Now(),
					)...),
			).
			Times(1)
		mocks.write.ExpectCommit()

		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String())).Return(nil).Once()
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String()), mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(assert.AnError).
			Once()

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, tok)
		assert.Nil(t, gotSess)
	})

	t.Run("failed to create token", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()
		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("", assert.AnError).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSession").
			WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						sess.ID,
						types.NewIDV7Random(),
						time.Now(),
						time.Now(),
						time.Now().Add(24*time.Hour),
						false,
						types.NullIDV7{},
						"password",
						false,
						pgtype.Text{},
						time.Now(),
					)...),
			).
			Times(1)
		mocks.write.ExpectRollback()

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, tok)
		assert.Nil(t, gotSess)
	})

	t.Run("failed to commit", func(t *testing.T) {
		i, mocks := getInstance(t)
		sess := testhelpers.GetTestSession(t, true)

		mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
			Return(24*time.Hour, nil).Once()
		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Once()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSession").
			WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, pgtype.Text{}).
			WillReturnRows(
				mocks.write.NewRows(testhelpers.SessionColumns).
					AddRow(testhelpers.SessionRow(
						sess.ID,
						types.NewIDV7Random(),
						time.Now(),
						time.Now(),
						time.Now().Add(24*time.Hour),
						false,
						types.NullIDV7{},
						"password",
						false,
						pgtype.Text{},
						time.Now(),
					)...),
			).
			Times(1)
		mocks.write.ExpectCommit().WillReturnError(assert.AnError)

		gotSess, tok, err := i.RefreshSession(t.Context(), sess, "")
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, tok)
		assert.Nil(t, gotSess)
	})
}

func Test_I_RefreshSession_DeviceName(t *testing.T) {
	for name, tc := range map[string]struct {
		given string
		want  pgtype.Text
	}{
		// The user renamed their device: the new name replaces the kept one.
		"renames the device": {"Julien's MacBook Air", db.FromString("Julien's MacBook Air")},
		// Without the header (or with nothing left once cleaned), null keeps
		// the name as it is.
		"keeps it without one":      {"", pgtype.Text{}},
		"cleans it":                 {"  Work\x00 laptop ", db.FromString("Work laptop")},
		"keeps it when it is blank": {" \x07 ", pgtype.Text{}},
	} {
		t.Run(name, func(t *testing.T) {
			i, mocks := getInstance(t)
			sess := testhelpers.GetTestSession(t, true)

			mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthLongSessionsDuration).
				Return(24*time.Hour, nil).Once()
			mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
				Return("mysecret", nil).Once()
			mocks.write.ExpectBegin()
			mocks.write.ExpectQuery("-- name: UpdateSession").
				WithArgs(sess.ID, testhelpers.PgxMockNullTimeInRange{Range: 24 * time.Hour}, pgtype.Bool{}, tc.want).
				WillReturnRows(mocks.write.NewRows(testhelpers.SessionColumns).AddRow(testhelpers.SessionRow(
					sess.ID, types.NewIDV7Random(), time.Now(), time.Now(), time.Now().Add(24*time.Hour), false,
					types.NullIDV7{}, "password", false, pgtype.Text{}, time.Now(),
				)...))
			mocks.write.ExpectCommit()
			mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String())).Return(nil).Once()
			mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", sess.ID.String()),
				mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
				Return(nil).Once()

			_, _, err := i.RefreshSession(t.Context(), sess, tc.given)
			require.NoError(t, err)
			require.NoError(t, mocks.write.ExpectationsWereMet())
		})
	}
}
