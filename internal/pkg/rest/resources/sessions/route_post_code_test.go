package sessions_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePost_Code(t *testing.T) {
	t.Run("a provider that checked a second factor opens the session", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)

		m.signin.On("TradeSignIn", mock.Anything, "abc", ws.NullID()).Return(signin.SignedIn{
			User: usr, Workspace: ws.ID(), Provider: signin.ProviderApple, MFA: true,
		}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.Method(signin.ProviderApple), MFA: true, Long: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		in := sessions.PostInput{Code: "abc", Long: true, WorkspaceID: ws.ID(), Workspace: ws}
		resp, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("otherwise the second factor is only proposed", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)

		m.signin.On("TradeSignIn", mock.Anything, "abc", mock.Anything).Return(signin.SignedIn{
			User: usr, Provider: signin.ProviderGoogle,
		}, nil).Once()
		m.mfa.On("SignIn", mock.Anything, mfa.Pending{
			User: usr.ID(), Method: signin.ProviderGoogle, Optional: true,
		}, "dev").Return(mfa.Outcome{}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Method: authPkg.Method(signin.ProviderGoogle),
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePost(t.Context(), sessions.PostInput{Code: "abc", DeviceToken: "dev"})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("an unknown, expired or used code is refused", func(t *testing.T) {
		r, m := getInstance(t)
		m.signin.On("TradeSignIn", mock.Anything, "abc", mock.Anything).
			Return(signin.SignedIn{}, signin.ErrInvalidCode).Once()

		_, err := r.HandlePost(t.Context(), sessions.PostInput{Code: "abc"})
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})
}

func Test_Resource_HandlePostReauth_SignInCode(t *testing.T) {
	t.Run("a sign-in at a linked provider makes the sign-in recent", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.SignInCode = "abc"
		sess := testhelpers.GetTestSession(t)

		m.signin.On("TradeReauth", mock.Anything, "abc", in.User.ID()).Return(false, nil).Once()
		m.auth.On("Reauthenticated", mock.Anything, in.Session.ID).Return(sess, nil).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("an invalid code is refused", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.SignInCode = "abc"

		m.signin.On("TradeReauth", mock.Anything, "abc", in.User.ID()).Return(false, signin.ErrInvalidCode).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})
}
