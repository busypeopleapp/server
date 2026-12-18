package auth_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/testhelpers"
)

func Test_I_CreateToken(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)
		session := testhelpers.GetTestSession(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Once()

		token, err := i.CreateToken(t.Context(), session)
		require.NoError(t, err)
		assert.NotEmpty(t, token)
	})

	t.Run("failed to get JWT secret setting", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)
		session := testhelpers.GetTestSession(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("", assert.AnError).Once()

		token, err := i.CreateToken(t.Context(), session)
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get JWT secret")
		assert.Empty(t, token)
	})
}

func Test_I_ParseToken(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)
		session := testhelpers.GetTestSession(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Times(2)
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", session.ID.String()), mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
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
		testhelpers.ExpectGetSessionByID(t, mocks.read, session.ID)

		token, err := i.CreateToken(t.Context(), session)
		require.NoError(t, err)

		gotSess, err := i.ParseToken(t.Context(), token)
		require.NoError(t, err)
		assert.Equal(t, testhelpers.GetTestSession(t), gotSess)
	})

	t.Run("failed to get JWT secret setting", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("", assert.AnError).Once()

		sess, err := i.ParseToken(t.Context(), "")
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to get JWT secret")
		assert.Nil(t, sess)
	})

	t.Run("bad token", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Once()

		refused := testhelpers.WatchMetric(t, "bp_auth_tokens_refused_total", "reason", "malformed")
		sess, err := i.ParseToken(t.Context(), "coucou")
		require.ErrorIs(t, err, auth.ErrTokenInvalid)
		refused(1)
		assert.Nil(t, sess)
	})

	t.Run("token with no claims", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("12345678901234567890123456789012", nil).Once()

		sess, err := i.ParseToken(
			t.Context(),
			"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.e30.F7RuromsB43IhE5ZNiHL6GKf_ubpfv040a9mzvXZIY4",
		)
		require.ErrorIs(t, err, auth.ErrTokenInvalid)
		assert.Nil(t, sess)
	})

	t.Run("issuer is not `BusyPeople`", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("12345678901234567890123456789012", nil).Once()

		/**
		{
		  "sub": "BusyPeople session",
		  "name": "John Doe",
		  "admin": true,
		  "iss": "not BusyPeople",  <--
		  "iat": 1516239022,
		  "exp": 2524608061,
		  "jti": "31ddd7ea-4871-71fc-8aca-112332f11876"
		}
		*/
		sess, err := i.ParseToken(
			t.Context(),
			"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJCdXN5UGVvcGxlIHNlc3Npb24iLCJuYW1lIjoiSm9obiBEb2UiLCJhZG1pbiI6dHJ1ZSwiaXNzIjoibm90IEJ1c3lQZW9wbGUiLCJpYXQiOjE1MTYyMzkwMjIsImV4cCI6MjUyNDYwODA2MSwianRpIjoiMzFkZGQ3ZWEtNDg3MS00MWZjLThhY2EtMTEyMzMyZjExODc2In0.KH5rUgYKghje77EVp2gW06ECW3f5RwZkomcsX8mNjYY",
		)
		require.ErrorIs(t, err, auth.ErrTokenInvalid)
		assert.Nil(t, sess)
	})

	t.Run("subject is not `BusyPeople session`", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("12345678901234567890123456789012", nil).Once()

		/**
		{
		  "sub": "another subject",  <--
		  "name": "John Doe",
		  "admin": true,
		  "iss": "BusyPeople",
		  "iat": 1516239022,
		  "exp": 2524608061,
		  "jti": "31ddd7ea-4871-71fc-8aca-112332f11876"
		}
		*/
		sess, err := i.ParseToken(
			t.Context(),
			"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJhbm90aGVyIHN1YmplY3QiLCJuYW1lIjoiSm9obiBEb2UiLCJhZG1pbiI6dHJ1ZSwiaXNzIjoiQnVzeVBlb3BsZSIsImlhdCI6MTUxNjIzOTAyMiwiZXhwIjoyNTI0NjA4MDYxLCJqdGkiOiIzMWRkZDdlYS00ODcxLTQxZmMtOGFjYS0xMTIzMzJmMTE4NzYifQ.sdyJPEnXvjSZs1Eanq4OGoWWUuVnmNz45_I7yRSUPjE",
		)
		require.ErrorIs(t, err, auth.ErrTokenInvalid)
		assert.Nil(t, sess)
	})

	t.Run("token is used before nbf", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("12345678901234567890123456789012", nil).Once()

		/**
		{
		  "sub": "BusyPeople session",
		  "name": "John Doe",
		  "admin": true,
		  "iss": "BusyPeople",
		  "iat": 1516239022,
		  "exp": 2524608061,
		  "nbf": 2524608061,  <--
		  "jti": "31ddd7ea-4871-71fc-8aca-112332f11876"
		}
		*/
		sess, err := i.ParseToken(
			t.Context(),
			"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJCdXN5UGVvcGxlIHNlc3Npb24iLCJuYW1lIjoiSm9obiBEb2UiLCJhZG1pbiI6dHJ1ZSwiaXNzIjoiQnVzeVBlb3BsZSIsImlhdCI6MTUxNjIzOTAyMiwiZXhwIjoyNTI0NjA4MDYxLCJuYmYiOjI1MjQ2MDgwNjEsImp0aSI6IjMxZGRkN2VhLTQ4NzEtNDFmYy04YWNhLTExMjMzMmYxMTg3NiJ9.eJtG8FVok-XFWLB0ZS42VvX26L4SuJlBUyA_IWJtS_8",
		)
		require.ErrorIs(t, err, auth.ErrTokenDate)
		assert.Nil(t, sess)
	})

	t.Run("token has expired", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("12345678901234567890123456789012", nil).Once()

		/**
		{
		  "sub": "BusyPeople session",
		  "name": "John Doe",
		  "admin": true,
		  "iss": "BusyPeople",
		  "iat": 1516239022,
		  "exp": 1516239022,   <--
		  "jti": "31ddd7ea-4871-71fc-8aca-112332f11876"
		}
		*/
		refused := testhelpers.WatchMetric(t, "bp_auth_tokens_refused_total", "reason", "expired")
		sess, err := i.ParseToken(
			t.Context(),
			"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJCdXN5UGVvcGxlIHNlc3Npb24iLCJuYW1lIjoiSm9obiBEb2UiLCJhZG1pbiI6dHJ1ZSwiaXNzIjoiQnVzeVBlb3BsZSIsImlhdCI6MTUxNjIzOTAyMiwiZXhwIjoxNTE2MjM5MDIyLCJqdGkiOiIzMWRkZDdlYS00ODcxLTQxZmMtOGFjYS0xMTIzMzJmMTE4NzYifQ.Uhk2ToJE_NSKEqbAMtygE6o1-oQWWQ1hiIK0i1P2spo",
		)
		require.ErrorIs(t, err, auth.ErrTokenDate)
		refused(1)
		assert.Nil(t, sess)
	})

	t.Run("token has an invalid session id", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("12345678901234567890123456789012", nil).Once()

		/**
		{
		  "sub": "BusyPeople session",
		  "name": "John Doe",
		  "admin": true,
		  "iss": "BusyPeople",
		  "iat": 1516239022,
		  "exp": 2524608061,
		  "jti": "coucou"  <--
		}
		*/
		sess, err := i.ParseToken(
			t.Context(),
			"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJCdXN5UGVvcGxlIHNlc3Npb24iLCJuYW1lIjoiSm9obiBEb2UiLCJhZG1pbiI6dHJ1ZSwiaXNzIjoiQnVzeVBlb3BsZSIsImlhdCI6MTUxNjIzOTAyMiwiZXhwIjoyNTI0NjA4MDYxLCJqdGkiOiJjb3Vjb3UifQ.6IulgforBJOvWJnAsDeoQBgiR2kSiKjyrFXAo1YwFns",
		)
		require.ErrorIs(t, err, auth.ErrTokenInvalid)
		require.ErrorContains(t, err, "invalid session id")
		assert.Nil(t, sess)
	})

	t.Run("no such session", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)
		session := testhelpers.GetTestSession(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Times(2)
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", session.ID.String()), mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(db.ErrNoRows).
			Once()

		token, err := i.CreateToken(t.Context(), session)
		require.NoError(t, err)

		refused := testhelpers.WatchMetric(t, "bp_auth_tokens_refused_total", "reason", "unknown_session")
		gotSess, err := i.ParseToken(t.Context(), token)
		require.ErrorIs(t, err, auth.ErrTokenDate)
		require.ErrorContains(t, err, "session expired")
		refused(1)
		assert.Nil(t, gotSess)
	})

	t.Run("failed to search for session", func(t *testing.T) {
		i, mocks := getInstance(t)
		_ = testhelpers.GetTestUser(t)
		session := testhelpers.GetTestSession(t)

		mocks.settings.On("GetString", mock.Anything, mock.Anything, auth.SettingsJWTSecret).
			Return("mysecret", nil).Times(2)
		mocks.store.On("Once", mock.Anything, fmt.Sprintf("session:%s", session.ID.String()), mock.AnythingOfType("**repository.Session"), mock.AnythingOfType("time.Duration"), mock.Anything).
			Return(assert.AnError).
			Once()

		token, err := i.CreateToken(t.Context(), session)
		require.NoError(t, err)

		gotSess, err := i.ParseToken(t.Context(), token)
		require.ErrorIs(t, err, assert.AnError)
		assert.Nil(t, gotSess)
	})
}
