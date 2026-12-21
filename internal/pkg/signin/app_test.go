package signin_test

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
	"time"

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
	confirmed := time.Now().Add(-10 * time.Minute).Truncate(time.Second)

	params := func(m *mocks, usr users.User) signin.AppParams {
		return signin.AppParams{
			User: usr.ID(), Workspace: types.NewNullIDV7FromIDV7(&m.ws), Method: signin.ProviderGoogle, MFA: true,
			AuthenticatedAt: confirmed, Challenge: challenge, Redirect: signin.AppScheme,
		}
	}
	ws := func(m *mocks) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&m.ws) }

	t.Run("the verifier trades the code once, for the browser's sign-in", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		code := grant.Code
		signed, err := i.TradeApp(t.Context(), code, verifier, ws(m))
		require.NoError(t, err)
		assert.Equal(t, usr.ID(), signed.User.ID())
		assert.Equal(t, m.ws, signed.Workspace)
		assert.Equal(t, signin.ProviderGoogle, signed.Provider)
		assert.True(t, signed.MFA)
		assert.True(t, confirmed.Equal(signed.AuthenticatedAt), "the browser's confirmation, not now")

		_, err = i.TradeApp(t.Context(), code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a wrong verifier uses the code up", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		code := grant.Code
		_, err = i.TradeApp(t.Context(), code, strings.Repeat("w", 43), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
		_, err = i.TradeApp(t.Context(), code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("the code works in its workspace only", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		code := grant.Code
		other := types.NewIDV7Random()
		_, err = i.TradeApp(t.Context(), code, verifier, types.NewNullIDV7FromIDV7(&other))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a deactivated account gets no session", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := users.UserFromDB(&repository.User{ID: types.NewIDV7Random(), Email: "gone@bar.com"}, nil, nil, nil, nil)
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		code := grant.Code
		_, err = i.TradeApp(t.Context(), code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a sign-in code is not an app code, and the other way", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		code := grant.Code
		_, err = i.TradeSignIn(t.Context(), code, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("an out-of-band code is short, lives longer, and reads however it is typed", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		p := params(m, usr)
		p.Redirect = signin.AppOOB

		grant, err := i.AppCode(t.Context(), p)
		require.NoError(t, err)
		require.Len(t, grant.Code, signin.OOBCodeLength)
		assert.Regexp(t, `^[0-9A-HJKMNP-TV-Z]{12}$`, grant.Code)
		assert.WithinDuration(t, time.Now().Add(signin.OOBCodeTTL), grant.Expires, 5*time.Second)
		typed := strings.ToLower(grant.Code[:4] + " " + grant.Code[4:8] + "-" + grant.Code[8:])
		signed, err := i.TradeApp(t.Context(), typed, verifier, ws(m))
		require.NoError(t, err)
		assert.Equal(t, usr.ID(), signed.User.ID())
	})

	t.Run("a code outside any workspace opens an instance admin's session outside any", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		admin := testhelpers.GetTestAdminUser(t)
		m.users.On("Get", mock.Anything, admin.ID()).Return(admin, nil).Once()
		p := params(m, admin)
		p.Workspace = types.NullIDV7{}

		grant, err := i.AppCode(t.Context(), p)
		require.NoError(t, err)
		signed, err := i.TradeApp(t.Context(), grant.Code, verifier, types.NullIDV7{})
		require.NoError(t, err)
		assert.Equal(t, admin.ID(), signed.User.ID())
		assert.True(t, signed.Workspace.Zero())
	})

	t.Run("a code outside any workspace is not traded in one, nor the other way", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		admin := testhelpers.GetTestAdminUser(t)
		outside := params(m, admin)
		outside.Workspace = types.NullIDV7{}

		grant, err := i.AppCode(t.Context(), outside)
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), grant.Code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)

		grant, err = i.AppCode(t.Context(), params(m, admin))
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), grant.Code, verifier, types.NullIDV7{})
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a code outside any workspace needs an instance admin still", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		p := params(m, usr)
		p.Workspace = types.NullIDV7{}

		grant, err := i.AppCode(t.Context(), p)
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), grant.Code, verifier, types.NullIDV7{})
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a code expires", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		m.store.Elapse(signin.CodeTTL)
		_, err = i.TradeApp(t.Context(), grant.Code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a code that did not keep the browser's confirmation opens nothing", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		p := params(m, testhelpers.GetTestUser(t))
		p.AuthenticatedAt = time.Time{}

		grant, err := i.AppCode(t.Context(), p)
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), grant.Code, verifier, ws(m))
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
		"urn:ietf:wg:oauth:2.0:oob":         true,
		"urn:ietf:wg:oauth:2.0:oob:auto":    false,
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

func TestInstance_TradeAppReauth(t *testing.T) {
	t.Parallel()
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	confirmed := time.Now().Add(-time.Minute).Truncate(time.Second)

	params := func(m *mocks, usr users.User) signin.AppParams {
		return signin.AppParams{
			Intent: signin.IntentAppReauth, User: usr.ID(), Workspace: types.NewNullIDV7FromIDV7(&m.ws),
			Method: signin.ProviderGoogle, AuthenticatedAt: confirmed, Challenge: challenge, Redirect: signin.AppScheme,
		}
	}
	ws := func(m *mocks) types.NullIDV7 { return types.NewNullIDV7FromIDV7(&m.ws) }

	t.Run("the verifier trades the code once, for the browser's confirmation", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		at, err := i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), ws(m))
		require.NoError(t, err)
		assert.True(t, confirmed.Equal(at))

		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a reauth code opens no session", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeApp(t.Context(), grant.Code, verifier, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
		_, err = i.TradeSignIn(t.Context(), grant.Code, ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a sign-in code confirms nothing", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		p := params(m, usr)
		p.Intent = signin.IntentApp

		grant, err := i.AppCode(t.Context(), p)
		require.NoError(t, err)
		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
		_, err = i.TradeReauth(t.Context(), grant.Code, usr.ID())
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("another user's code is refused", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, types.NewIDV7Random(), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("another workspace's code is refused, and one outside any", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		other := types.NewIDV7Random()
		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), types.NewNullIDV7FromIDV7(&other))
		require.ErrorIs(t, err, signin.ErrInvalidCode)

		grant, err = i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), types.NullIDV7{})
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a wrong verifier uses the code up", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		_, err = i.TradeAppReauth(t.Context(), grant.Code, strings.Repeat("w", 43), usr.ID(), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("a code expires", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		grant, err := i.AppCode(t.Context(), params(m, usr))
		require.NoError(t, err)
		m.store.Elapse(signin.CodeTTL)
		_, err = i.TradeAppReauth(t.Context(), grant.Code, verifier, usr.ID(), ws(m))
		require.ErrorIs(t, err, signin.ErrInvalidCode)
	})

	t.Run("an out-of-band code works too", func(t *testing.T) {
		t.Parallel()
		i, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		p := params(m, usr)
		p.Redirect = signin.AppOOB

		grant, err := i.AppCode(t.Context(), p)
		require.NoError(t, err)
		require.Len(t, grant.Code, signin.OOBCodeLength)
		at, err := i.TradeAppReauth(t.Context(), strings.ToLower(grant.Code), verifier, usr.ID(), ws(m))
		require.NoError(t, err)
		assert.True(t, confirmed.Equal(at))
	})
}
