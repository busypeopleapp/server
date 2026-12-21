package auth_test

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_I_CreateSession_Device(t *testing.T) {
	i, mocks := getInstance(t)
	user := testhelpers.GetTestUser(t)
	ip := net.ParseIP("203.0.113.4")
	addr := netip.MustParseAddr("203.0.113.4")
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 14.5; rv:133.0) Gecko/20100101 Firefox/133.0"

	mocks.settings.On("GetDuration", mock.Anything, mock.Anything, auth.SettingsAuthShortSessionsDuration).
		Return(time.Hour, nil).Once()
	mocks.geoip.On("Lookup", ip).Return(geoip.Location{Country: "FR", City: "Paris"}, true).Once()
	id := types.NewIDV7Random()
	mocks.write.ExpectQuery("-- name: InsertSession").
		WithArgs(user.ID(), testhelpers.PgxMockTimeInRange{Range: time.Hour}, false, types.NullIDV7{}, "password", false,
			pgtype.Text{}, "desktop", db.FromString("1.4.2"), ua, &addr, db.FromString("FR"), pgtype.Text{},
			db.FromString("Paris"), testhelpers.PgxMockTimeInRange{Range: time.Minute},
			db.FromString("Julien’s MacBook Pro")).
		WillReturnRows(mocks.write.NewRows(testhelpers.SessionColumns).AddRow(testhelpers.SessionRow(
			id, user.ID(), time.Now(), time.Now(), time.Now().Add(time.Hour), false, types.NullIDV7{}, "password",
			false, pgtype.Text{}, time.Now(),
		)...))
	mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(m messages.Message) bool {
		started, ok := m.(*messages.SessionStarted)
		return ok && started.SessionID == id && started.UserID == user.ID()
	})).Return(types.NewIDV7Random(), nil).Once()

	_, err := i.CreateSession(t.Context(), auth.CreateSessionParams{
		User:   user,
		Method: auth.MethodPassword,
		Device: auth.NewDevice("desktop/1.4.2", "Julien%E2%80%99s MacBook Pro", ua, ip),
	})
	require.NoError(t, err)
	require.NoError(t, mocks.write.ExpectationsWereMet())
}

func Test_I_DeleteSession(t *testing.T) {
	t.Run("signs the session out", func(t *testing.T) {
		i, mocks := getInstance(t)
		id, user := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionEnded").
			WithArgs(id, "signed_out").
			WillReturnRows(mocks.write.NewRows([]string{"id", "user"}).AddRow(id, user))
		expectEnded(mocks, user, []types.IDV7{id}, "signed_out")
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return(nil).Once()

		ended := testhelpers.WatchMetric(t, "bp_auth_sessions_ended_total", "reason", "signed_out")
		require.NoError(t, i.DeleteSession(t.Context(), id))
		ended(1)
	})

	t.Run("already ended", func(t *testing.T) {
		i, mocks := getInstance(t)
		id := types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionEnded").
			WithArgs(id, "signed_out").
			WillReturnError(db.ErrNoRows)

		require.NoError(t, i.DeleteSession(t.Context(), id))
	})

	t.Run("database error", func(t *testing.T) {
		i, mocks := getInstance(t)
		id := types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionEnded").
			WithArgs(id, "signed_out").
			WillReturnError(assert.AnError)

		require.ErrorIs(t, i.DeleteSession(t.Context(), id), assert.AnError)
	})
}

func Test_I_EndUserSession(t *testing.T) {
	t.Run("ends it", func(t *testing.T) {
		i, mocks := getInstance(t)
		id, user := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionEndedForUser").
			WithArgs(id, user, "ended_elsewhere").
			WillReturnRows(mocks.write.NewRows([]string{"id"}).AddRow(id))
		expectEnded(mocks, user, []types.IDV7{id}, "ended_elsewhere")
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", id.String())).Return(nil).Once()

		require.NoError(t, i.EndUserSession(t.Context(), user, id, auth.EndReasonEndedElsewhere))
	})

	t.Run("not one of the user's active sessions", func(t *testing.T) {
		i, mocks := getInstance(t)
		id, user := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionEndedForUser").
			WithArgs(id, user, "ended_elsewhere").
			WillReturnError(db.ErrNoRows)

		require.ErrorIs(
			t,
			i.EndUserSession(t.Context(), user, id, auth.EndReasonEndedElsewhere),
			auth.ErrSessionNotFound,
		)
	})
}

func Test_I_ListUserSessions(t *testing.T) {
	t.Run("a page, the current session first", func(t *testing.T) {
		i, mocks := getInstance(t)
		user, current, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		row := func(id types.IDV7) []any {
			return append(testhelpers.SessionRow(
				id, user, time.Now(), time.Now(), time.Now().Add(time.Hour), false, types.NullIDV7{}, "password",
				false, pgtype.Text{}, time.Now(),
			), pgtype.Text{}, pgtype.Text{})
		}

		mocks.read.ExpectQuery("-- name: CountSessionsActiveByUser").
			WithArgs(user).
			WillReturnRows(mocks.read.NewRows([]string{"count"}).AddRow(int64(3)))
		// The current session first, whatever its last use.
		mocks.read.ExpectQuery(`(?s)-- name: SelectSessionsActiveByUser.*ORDER BY \(s\.id = \$2::UUID\) DESC, s\.last_used_at DESC`).
			WithArgs(user, current, int32(0), int32(2)).
			WillReturnRows(mocks.read.NewRows(append(testhelpers.SessionColumns, "workspace_name", "workspace_slug")).
				AddRow(row(current)...).AddRow(row(other)...))

		rows, total, err := i.ListUserSessions(t.Context(), user, current, 0, 2)
		require.NoError(t, err)
		assert.Equal(t, int64(3), total)
		require.Len(t, rows, 2)
		assert.Equal(t, current, rows[0].Session.ID)
		assert.Equal(t, other, rows[1].Session.ID)
		require.NoError(t, mocks.read.ExpectationsWereMet())
	})

	t.Run("past the end, no page", func(t *testing.T) {
		i, mocks := getInstance(t)
		user := types.NewIDV7Random()

		mocks.read.ExpectQuery("-- name: CountSessionsActiveByUser").
			WithArgs(user).
			WillReturnRows(mocks.read.NewRows([]string{"count"}).AddRow(int64(3)))

		rows, total, err := i.ListUserSessions(t.Context(), user, types.NewIDV7Random(), 3, 20)
		require.NoError(t, err)
		assert.Equal(t, int64(3), total)
		assert.Empty(t, rows)
		require.NoError(t, mocks.read.ExpectationsWereMet())
	})
}

func Test_I_EndOtherSessions(t *testing.T) {
	t.Run("keeps one, outside a transaction", func(t *testing.T) {
		i, mocks := getInstance(t)
		user, keep := types.NewIDV7Random(), types.NewIDV7Random()
		a, b := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionsEndedForUser").
			WithArgs(user, "ended_elsewhere", types.NewNullIDV7FromIDV7(&keep), types.NullIDV7{}).
			WillReturnRows(mocks.write.NewRows([]string{"id"}).AddRow(a).AddRow(b))
		expectEnded(mocks, user, []types.IDV7{a, b}, "ended_elsewhere")
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", a.String())).Return(nil).Once()
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", b.String())).Return(nil).Once()

		ended, err := i.EndOtherSessions(
			t.Context(),
			user,
			types.NewNullIDV7FromIDV7(&keep),
			auth.EndReasonEndedElsewhere,
		)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{a, b}, ended)
	})

	t.Run("in a transaction, the cache waits for the commit", func(t *testing.T) {
		i, mocks := getInstance(t)
		user, a := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectBegin()
		mocks.write.ExpectQuery("-- name: UpdateSessionsEndedForUser").
			WithArgs(user, "password_reset", types.NullIDV7{}, types.NullIDV7{}).
			WillReturnRows(mocks.write.NewRows([]string{"id"}).AddRow(a))
		tx, err := mocks.write.Begin(t.Context())
		require.NoError(t, err)
		mocks.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()

		ended, err := i.EndOtherSessions(t.Context(), user, types.NullIDV7{}, auth.EndReasonPasswordReset, tx)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{a}, ended)
		mocks.store.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
	})

	t.Run("none to end", func(t *testing.T) {
		i, mocks := getInstance(t)
		user := types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionsEndedForUser").
			WithArgs(user, "password_changed", types.NullIDV7{}, types.NullIDV7{}).
			WillReturnRows(mocks.write.NewRows([]string{"id"}))

		ended, err := i.EndOtherSessions(t.Context(), user, types.NullIDV7{}, auth.EndReasonPasswordChanged)
		require.NoError(t, err)
		assert.Empty(t, ended)
	})
}

func Test_I_EndWorkspaceSessions(t *testing.T) {
	t.Run("ends the sessions of the workspace only", func(t *testing.T) {
		i, mocks := getInstance(t)
		user, ws, a := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionsEndedForUser").
			WithArgs(user, "ended_by_admin", types.NullIDV7{}, types.NewNullIDV7FromIDV7(&ws)).
			WillReturnRows(mocks.write.NewRows([]string{"id"}).AddRow(a))
		expectEnded(mocks, user, []types.IDV7{a}, "ended_by_admin")
		mocks.store.On("Delete", mock.Anything, fmt.Sprintf("session:%s", a.String())).Return(nil).Once()

		ended, err := i.EndWorkspaceSessions(t.Context(), user, ws, types.NullIDV7{}, auth.EndReasonEndedByAdmin)
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{a}, ended)
	})

	t.Run("none to end", func(t *testing.T) {
		i, mocks := getInstance(t)
		user, ws := types.NewIDV7Random(), types.NewIDV7Random()

		mocks.write.ExpectQuery("-- name: UpdateSessionsEndedForUser").
			WithArgs(user, "ended_by_admin", types.NullIDV7{}, types.NewNullIDV7FromIDV7(&ws)).
			WillReturnRows(mocks.write.NewRows([]string{"id"}))

		ended, err := i.EndWorkspaceSessions(t.Context(), user, ws, types.NullIDV7{}, auth.EndReasonEndedByAdmin)
		require.NoError(t, err)
		assert.Empty(t, ended)
	})
}

func Test_I_ParseToken_Ended(t *testing.T) {
	tests := []struct {
		name   string
		reason pgtype.Text
		check  func(t *testing.T, err error)
	}{
		{
			name:   "ended: its reason",
			reason: db.FromString("ended_elsewhere"),
			check: func(t *testing.T, err error) {
				t.Helper()
				ended, ok := errors.AsType[*auth.SessionEndedError](err)
				require.True(t, ok)
				assert.Equal(t, auth.EndReasonEndedElsewhere, ended.Reason)
			},
		},
		{
			name: "expired without a reason",
			check: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, auth.ErrTokenDate)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i, mocks := getInstance(t)
			session := testhelpers.GetTestSession(t)
			mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
				Return("mysecret", nil).Times(2)
			mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", session.ID.String()),
				mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
				Return(nil).
				Run(func(args mock.Arguments) {
					ended := *session
					ended.Expiration = time.Now().Add(-time.Minute)
					ended.EndReason = tt.reason
					*args.Get(2).(**repository.Session) = &ended
					_ = args.Get(4).(cachestore.OnceFn)
				}).Once()

			token, err := i.CreateToken(t.Context(), session)
			require.NoError(t, err)
			_, err = i.ParseToken(t.Context(), token)
			tt.check(t, err)
		})
	}
}

func Test_ParseClient(t *testing.T) {
	browser := "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0"
	tests := []struct {
		name, header, ua string
		want             auth.Client
	}{
		{"web with version", "web/1.2.3", browser, auth.Client{Kind: auth.ClientKindWeb, Version: "1.2.3"}},
		{"dev version", "desktop/dev", "", auth.Client{Kind: auth.ClientKindDesktop, Version: "dev"}},
		{"pre-release", "iphone/1.2.3-rc.1", "", auth.Client{Kind: auth.ClientKindIphone, Version: "1.2.3-rc.1"}},
		{"case and spaces", " Android / 2.0 ", "", auth.Client{Kind: auth.ClientKindAndroid, Version: "2.0"}},
		{"no version", "ipad", "", auth.Client{Kind: auth.ClientKindIpad}},
		{"command line app", "cli/1.0.0", "", auth.Client{Kind: auth.ClientKindCli, Version: "1.0.0"}},
		{"invalid version dropped", "web/1.2 3<script>", "", auth.Client{Kind: auth.ClientKindWeb}},
		{"unknown kind", "tv/1.0", "", auth.Client{Kind: auth.ClientKindUnknown, Version: "1.0"}},
		{"no header, a browser", "", browser, auth.Client{Kind: auth.ClientKindWeb}},
		{"no header, not a browser", "", "curl/8.7.1", auth.Client{Kind: auth.ClientKindUnknown}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, auth.ParseClient(tt.header, tt.ua))
		})
	}
}

func Test_TruncateUserAgent(t *testing.T) {
	long := ""
	for len(long) < 300 {
		long += "é"
	}
	got := auth.TruncateUserAgent(long)
	assert.LessOrEqual(t, len(got), 256)
	assert.Equal(t, "short", auth.TruncateUserAgent("short"))
	for _, r := range got {
		assert.Equal(t, 'é', r)
	}
}

// expectEnded expects the SessionsEnded message of ended sessions.
func expectEnded(m *mocks, user types.IDV7, sessions []types.IDV7, reason string) {
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(msg messages.Message) bool {
		ended, ok := msg.(*messages.SessionsEnded)
		return ok && ended.UserID == user && assert.ObjectsAreEqual(sessions, ended.SessionIDs) &&
			ended.Reason == reason
	})).Return(types.NewIDV7Random(), nil).Once()
}
