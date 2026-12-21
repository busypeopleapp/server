package sessions_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePostApp(t *testing.T) {
	challenge := strings.Repeat("c", 43)

	input := func(t *testing.T) sessions.PostAppInput {
		t.Helper()
		sess := testhelpers.GetTestSession(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess.Workspace = ws.NullID()
		sess.Method = signin.ProviderGoogle
		sess.Mfa = true
		return sessions.PostAppInput{
			Session: *sess, User: testhelpers.GetTestUser(t),
			Challenge: challenge, ChallengeMethod: "S256", Redirect: "http://127.0.0.1:49152/callback", State: "s t",
		}
	}

	t.Run("the code carries the browser's sign-in, and goes back with the state", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t)
		m.signin.On("AppCode", mock.Anything, signin.AppParams{
			Intent:          signin.IntentApp,
			User:            in.User.ID(),
			Workspace:       in.Session.Workspace,
			Method:          signin.ProviderGoogle,
			MFA:             true,
			AuthenticatedAt: in.Session.AuthenticatedAt,
			Challenge:       challenge,
			Redirect:        in.Redirect,
		}).Return(signin.AppGrant{Code: "abc", Expires: time.Now().Add(signin.CodeTTL)}, nil).Once()

		resp, err := r.HandlePostApp(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(sessions.AppOutput)
		require.True(t, ok)
		assert.Equal(t, "abc", out.Code)
		u, err := url.Parse(out.Redirect)
		require.NoError(t, err)
		assert.Equal(t, "127.0.0.1:49152", u.Host)
		assert.Equal(t, "abc", u.Query().Get("code"))
		assert.Equal(t, "s t", u.Query().Get("state"))
	})

	t.Run("a redirect that is not the app's is refused", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t)
		in.Redirect = "https://evil.example/callback"
		m.signin.On("AppCode", mock.Anything, mock.Anything).Return(signin.AppGrant{}, signin.ErrBadRedirect).Once()

		_, err := r.HandlePostApp(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("out of band, the browser gets the code and no redirect", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t)
		in.Redirect = signin.AppOOB
		m.signin.On("AppCode", mock.Anything, mock.MatchedBy(func(p signin.AppParams) bool {
			return p.Redirect == signin.AppOOB
		})).Return(signin.AppGrant{Code: "7KQ4M2XH9TBD", Expires: time.Now().Add(signin.OOBCodeTTL)}, nil).Once()

		resp, err := r.HandlePostApp(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.AppOutput)
		require.True(t, ok)
		assert.Equal(t, "7KQ4M2XH9TBD", out.Code)
		assert.Empty(t, out.Redirect)
	})

	t.Run("an instance admin outside any workspace gets a code outside any", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t)
		in.User = testhelpers.GetTestAdminUser(t)
		in.Session.Workspace = types.NullIDV7{}
		m.signin.On("AppCode", mock.Anything, mock.MatchedBy(func(p signin.AppParams) bool {
			return !p.Workspace.Valid && p.User == in.User.ID()
		})).Return(signin.AppGrant{Code: "abc", Expires: time.Now().Add(signin.CodeTTL)}, nil).Once()

		resp, err := r.HandlePostApp(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("a reauth code needs a browser session that confirmed it recently", func(t *testing.T) {
		r, _ := getInstance(t)
		in := input(t)
		in.Intent = "reauth"
		in.Session.AuthenticatedAt = time.Now().Add(-10 * time.Minute)

		_, err := r.HandlePostApp(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.RecentAuthRequired, restErr.Type)
		assert.Equal(t, http.StatusForbidden, restErr.Type.GetStatus())
	})

	t.Run("a reauth code carries the browser's confirmation, and goes back with the state", func(t *testing.T) {
		r, m := getInstance(t)
		in := input(t)
		in.Intent = "reauth"
		in.Session.AuthenticatedAt = time.Now().Add(-time.Minute)
		m.signin.On("AppCode", mock.Anything, signin.AppParams{
			Intent: signin.IntentAppReauth, User: in.User.ID(), Workspace: in.Session.Workspace,
			Method: signin.ProviderGoogle, MFA: true, AuthenticatedAt: in.Session.AuthenticatedAt,
			Challenge: challenge, Redirect: in.Redirect,
		}).Return(signin.AppGrant{Code: "abc", Expires: time.Now().Add(signin.CodeTTL)}, nil).Once()

		resp, err := r.HandlePostApp(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(sessions.AppOutput)
		require.True(t, ok)
		u, err := url.Parse(out.Redirect)
		require.NoError(t, err)
		assert.Equal(t, "abc", u.Query().Get("code"))
		assert.Equal(t, "s t", u.Query().Get("state"))
	})

	t.Run("anyone else outside a workspace is not an instance admin", func(t *testing.T) {
		r, _ := getInstance(t)
		in := input(t)
		in.Session.Workspace = types.NullIDV7{}

		_, err := r.HandlePostApp(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.NotInstanceAdmin, restErr.Type)
		assert.Equal(t, http.StatusForbidden, restErr.Type.GetStatus())
	})
}

func Test_Resource_HandlePost_AppCode(t *testing.T) {
	t.Run("the code and its verifier open a long app session", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)

		confirmed := time.Now().Add(-10 * time.Minute)

		m.signin.On("TradeApp", mock.Anything, "abc", "verifier", ws.NullID()).Return(signin.SignedIn{
			User: usr, Workspace: ws.ID(), Provider: signin.ProviderGoogle, MFA: true, AuthenticatedAt: confirmed,
		}, nil).Once()
		// The browser confirmed it was the user 10 minutes ago: the app's
		// session keeps that, and is not a recent sign-in.
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{
				Client: authPkg.Client{Kind: authPkg.ClientKindDesktop, Version: "1.0.0"},
				Name:   "Julien\u2019s MacBook Pro",
			},
			User: usr, Workspace: ws.NullID(), Method: authPkg.Method(signin.ProviderGoogle), MFA: true, Long: true,
			AuthenticatedAt: confirmed,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		in := sessions.PostInput{
			Code: "abc", CodeVerifier: "verifier", WorkspaceID: ws.ID(), Workspace: ws, Client: "desktop/1.0.0",
			Device: "Julien%E2%80%99s MacBook Pro",
		}
		resp, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("a wrong verifier, or a used code, is refused", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.On("TradeApp", mock.Anything, "abc", "verifier", mock.Anything).
			Return(signin.SignedIn{}, signin.ErrInvalidCode).Once()

		_, err := r.HandlePost(t.Context(), sessions.PostInput{Code: "abc", CodeVerifier: "verifier"})
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})
}
