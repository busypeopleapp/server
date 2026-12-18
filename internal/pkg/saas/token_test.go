package saas_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/saas"
)

func Test_Instance_Verify(t *testing.T) {
	public, private := newKey(t)

	expectRecorded := func(m *mocks, id string, rows int64) {
		m.write.ExpectExec("-- name: InsertSaaSToken").
			WithArgs(id, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", rows))
	}

	t.Run("switched off, even a valid token is refused, unread", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(m, false)

		require.ErrorIs(t, i.Verify(t.Context(), sign(t, private, nil)), saas.ErrDisabled)
	})

	t.Run("a failure to read the switch is not a disabled SaaS", func(t *testing.T) {
		i, m := getInstance(t)
		m.settings.On("GetBool", mock.Anything, saas.SettingsCategory, saas.SettingsEnabled).
			Return(false, assert.AnError).Once()

		err := i.Verify(t.Context(), sign(t, private, nil))
		require.ErrorIs(t, err, assert.AnError)
		assert.NotErrorIs(t, err, saas.ErrDisabled)
	})

	t.Run("without a key, no SaaS manages the instance", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(m, true)
		expectKeys(m, "")

		require.ErrorIs(t, i.Verify(t.Context(), sign(t, private, nil)), saas.ErrDisabled)
	})

	t.Run("a valid token is accepted once, its id recorded", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(m, true)
		expectKeys(m, public)
		expectAudience(m)
		expectRecorded(m, "token-1", 1)

		require.NoError(t, i.Verify(t.Context(), sign(t, private, nil)))
	})

	t.Run("a token already used is refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(m, true)
		expectKeys(m, public)
		expectAudience(m)
		expectRecorded(m, "token-1", 0)

		require.ErrorIs(t, i.Verify(t.Context(), sign(t, private, nil)), saas.ErrInvalidToken)
	})

	t.Run("any of the keys signs, so they rotate", func(t *testing.T) {
		i, m := getInstance(t)
		other, _ := newKey(t)
		expectEnabled(m, true)
		expectKeys(m, other+"\n"+public)
		expectAudience(m)
		expectRecorded(m, "token-1", 1)

		require.NoError(t, i.Verify(t.Context(), sign(t, private, nil)))
	})

	t.Run("the audience may end with a slash", func(t *testing.T) {
		i, m := getInstance(t)
		expectEnabled(m, true)
		expectKeys(m, public)
		expectAudience(m)
		expectRecorded(m, "token-1", 1)

		require.NoError(t, i.Verify(t.Context(), sign(t, private, func(c *jwt.RegisteredClaims) {
			c.Audience = jwt.ClaimStrings{testAudience + "/"}
		})))
	})

	_, stranger := newKey(t)
	for name, tc := range map[string]struct {
		key  func() string
		edit func(*jwt.RegisteredClaims)
	}{
		"missing":                  {key: func() string { return "" }},
		"malformed":                {key: func() string { return "not.a.token" }},
		"signed by another key":    {key: func() string { return sign(t, stranger, nil) }},
		"for another instance":     {edit: func(c *jwt.RegisteredClaims) { c.Audience = jwt.ClaimStrings{"https://other.test"} }},
		"without expiry":           {edit: func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }},
		"expired":                  {edit: func(c *jwt.RegisteredClaims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }},
		"valid more than a minute": {edit: func(c *jwt.RegisteredClaims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(2 * time.Minute)) }},
		"without id":               {edit: func(c *jwt.RegisteredClaims) { c.ID = "" }},
		"signed with HMAC": {key: func() string {
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
				Audience:  jwt.ClaimStrings{testAudience},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(30 * time.Second)),
				ID:        "token-1",
			}).SignedString([]byte(public))
			require.NoError(t, err)
			return token
		}},
	} {
		t.Run("a token "+name+" is refused", func(t *testing.T) {
			i, m := getInstance(t)
			expectEnabled(m, true)
			expectKeys(m, public)
			var token string
			if tc.key != nil {
				token = tc.key()
			} else {
				token = sign(t, private, tc.edit)
			}
			if token != "" {
				expectAudience(m)
			}

			err := i.Verify(t.Context(), token)
			require.ErrorIs(t, err, saas.ErrInvalidToken)
			assert.NotErrorIs(t, err, saas.ErrDisabled)
		})
	}
}

func Test_Instance_Enabled(t *testing.T) {
	public, _ := newKey(t)

	i, m := getInstance(t)
	expectEnabled(m, true)
	expectKeys(m, public)
	enabled, err := i.Enabled(t.Context())
	require.NoError(t, err)
	assert.True(t, enabled)

	expectEnabled(m, true)
	expectKeys(m, "")
	enabled, err = i.Enabled(t.Context())
	require.NoError(t, err)
	assert.False(t, enabled)

	expectEnabled(m, false)
	enabled, err = i.Enabled(t.Context())
	require.NoError(t, err)
	assert.False(t, enabled)
}
