package workspace_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

func TestMiddleware_SignInMethod(t *testing.T) {
	const key = workspacesettings.Key("auth.methods.google")

	t.Run("a session of a method the workspace turned off is refused", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.wsSettings.EXPECT().Bool(mock.Anything, wsID, key).Return(false, nil)

		called, rec := serveSession(t, m, wsID, &repository.Session{Method: "google", Mfa: true})

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.SignInMethodRevoked)
		var body struct {
			Data struct {
				Method string `json:"method"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "google", body.Data.Method)
	})

	t.Run("a session of an allowed method passes", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.wsSettings.EXPECT().Bool(mock.Anything, wsID, key).Return(true, nil)

		called, _ := serveSession(t, m, wsID, &repository.Session{Method: "google", Mfa: true})

		assert.True(t, called)
	})

	t.Run("a method without a setting is not checked", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.wsSettings.EXPECT().Bool(mock.Anything, wsID, workspacesettings.Key("auth.methods.token")).
			Return(false, workspacesettings.ErrUnknownSetting)

		called, _ := serveSession(t, m, wsID, &repository.Session{Method: "token", Mfa: true})

		assert.True(t, called)
	})

	t.Run("a session of a connection that no longer signs in is refused", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		method := "oidc:" + types.NewIDV7Random().String()
		mk.conns.EXPECT().MethodAllowed(mock.Anything, wsID, method).Return(false, nil)

		called, rec := serveSession(t, m, wsID, &repository.Session{Method: method, Mfa: true})

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.SignInMethodRevoked)
	})

	t.Run("a session of a usable connection passes", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		method := "oidc:" + types.NewIDV7Random().String()
		mk.conns.EXPECT().MethodAllowed(mock.Anything, wsID, method).Return(true, nil)

		called, _ := serveSession(t, m, wsID, &repository.Session{Method: method, Mfa: true})

		assert.True(t, called)
	})

	t.Run("a password session follows the connections' password rule", func(t *testing.T) {
		for _, allowed := range []bool{true, false} {
			m, mk, wsID := getMFAInstance(t)
			mk.conns.EXPECT().PasswordAllowed(mock.Anything, wsID).Return(allowed, nil)

			called, _ := serveSession(t, m, wsID, &repository.Session{Method: "password", Mfa: true})

			assert.Equal(t, allowed, called)
		}
	})

	t.Run("fails when the setting cannot be read", func(t *testing.T) {
		m, mk, wsID := getMFAInstance(t)
		mk.wsSettings.EXPECT().Bool(mock.Anything, wsID, key).Return(false, errors.New("boom"))

		called, rec := serveSession(t, m, wsID, &repository.Session{Method: "google", Mfa: true})

		assert.False(t, called)
		assertErrorType(t, rec, resterrors.Server)
	})
}
