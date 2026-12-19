package signin_test

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_AppCode(t *testing.T) {
	t.Parallel()
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	params := func(m *mocks, usr users.User) signin.AppParams {
		return signin.AppParams{
			User: usr.ID(), Workspace: m.ws, Method: signin.ProviderGoogle, MFA: true,
			Challenge: challenge, Redirect: signin.AppScheme,
		}
	}
	ws := func(m *mocks) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&m.ws) }

	t.Run("the verifier trades the code once, for the browser's sign-in", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()

		code, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		signed, err := i.TradeApp(t.Context(), code, verifier, ws(m))
		require.NoError(t, err)
		assert.Equal(t, usr.ID(), signed.User.ID())
		assert.Equal(t, m.ws, signed.Workspace)
		assert.Equal(t, signin.ProviderGoogle, signed.Provider)
		assert.True(t, signed.MFA)

		_, err = i.TradeApp(t.Context(), code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a wrong verifier uses the code up", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		code, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), code, strings.Repeat("w", 43), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
		_, err = i.TradeApp(t.Context(), code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("the code works in its workspace only", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		code, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		other := types.NewIDV7Random()
		_, err = i.TradeApp(t.Context(), code, verifier, types.NewNullIDV7FromIDV7(&other))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a deactivated account gets no session", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := users.UserFromDB(&repository.User{ID: types.NewIDV7Random(), Email: "gone@bar.com"}, nil, nil, nil, nil)
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()

		code, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a sign-in code is not an app code, and the other way", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		code, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeSignIn(t.Context(), code, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a challenge that is not S256 is refused", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		p := params(m, testhelpers.GetTestUser(t))
		p.Challenge = verifier[:42]
		_, err := i.AppCode(t.Context(), p)
		require.ErrorIs(t, err, signin.ErrBadRedirect)
	})
}

func TestCheckAppRedirect(t *testing.T) {
	t.Parallel()
	for redirect, ok := range map[string]bool{
		"busypeople://auth/callback":        true,
		"http://127.0.0.1:49152/callback":   true,
		"http://[::1]:49152/callback":       true,
		"http://127.0.0.1/callback":         false, // no port
		"http://127.0.0.1:80/callback":      false, // not an ephemeral port
		"http://localhost:49152/callback":   false, // a name may resolve elsewhere
		"https://127.0.0.1:49152/callback":  false,
		"http://127.0.0.1:49152/other":      false,
		"http://127.0.0.1:49152/callback?x": false,
		"http://10.0.0.1:49152/callback":    false,
		"http://evil.example/callback":      false,
		"busypeople://auth/callback/../x":   false,
		"busypeople://other":                false,
		"":                                  false,
	} {
		err := signin.CheckAppRedirect(redirect)
		if ok {
			assert.NoError(t, err, redirect)
		} else {
			assert.ErrorIs(t, err, signin.ErrBadRedirect, redirect)
		}
	}
}
