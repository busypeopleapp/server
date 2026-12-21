package sessions_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_SSO(t *testing.T) {
	method := "oidc:" + types.NewIDV7Random().String()

	t.Run("a workspace signing in with its identity providers only refuses passwords", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.ExpectedCalls = nil
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.signin.EXPECT().LDAPSignIn(mock.Anything, mock.Anything).Return(signin.SignedIn{}, signin.ErrNoLDAP).Once()
		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(true, nil).Once()
		m.signin.EXPECT().PasswordAllowed(mock.Anything, ws.ID()).Return(false, nil).Once()

		_, err := r.HandlePost(t.Context(), postInput(ws))
		restErr := requireRestError(t, err, resterrors.SignInMethodRevoked)
		require.NotNil(t, restErr.Data)
		require.NotNil(t, restErr.Data.Method)
		assert.Equal(t, "password", *restErr.Data.Method)
	})

	t.Run("a session its identity provider no longer lets in is ended at its refresh", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.ExpectedCalls = nil
		sess := testhelpers.GetTestSession(t)
		sess.Method = method

		m.signin.EXPECT().CheckSession(mock.Anything, sess.User, sess.Workspace, method).
			Return(signin.ErrSessionRevoked).Once()
		m.auth.On("DeleteSession", mock.Anything, sess.ID).Return(nil).Once()

		_, err := r.HandleRefreshGet(
			t.Context(),
			sessions.RefreshGetInput{Session: *sess, User: testhelpers.GetTestUser(t)},
		)
		restErr := requireRestError(t, err, resterrors.SignInMethodRevoked)
		require.NotNil(t, restErr.Data)
		require.NotNil(t, restErr.Data.Method)
		assert.Equal(t, method, *restErr.Data.Method)
	})

	t.Run("names the connection of a session", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.ExpectedCalls = nil
		sess := testhelpers.GetTestSession(t)
		sess.Method = method
		refreshed := *sess
		refreshed.Restricted = db.NullString("")

		m.signin.EXPECT().CheckSession(mock.Anything, sess.User, sess.Workspace, method).Return(nil).Once()
		m.signin.EXPECT().MethodName(mock.Anything, method).Return("Acme SSO", true).Once()
		m.auth.On("RefreshSession", mock.Anything, mock.Anything, "").Return(&refreshed, "jwt", nil).Once()

		resp, err := r.HandleRefreshGet(
			t.Context(),
			sessions.RefreshGetInput{Session: *sess, User: testhelpers.GetTestUser(t)},
		)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		require.NotNil(t, out.Session.MethodName)
		assert.Equal(t, "Acme SSO", *out.Session.MethodName)
	})
}

// requireRestError requires err to be a REST error of type typ.
func requireRestError(t *testing.T, err error, typ resterrors.ErrorType) *resterrors.Error {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, err)
	require.Equal(t, typ, restErr.Type)
	return restErr
}
