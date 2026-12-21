package sessions_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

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

func Test_Resource_HandlePostReauth(t *testing.T) {
	t.Run("the password makes the sign-in recent", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.Password = "secret"
		sess := testhelpers.GetTestSession(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(in.User, nil).Once()
		m.auth.On("Reauthenticated", mock.Anything, in.Session.ID).Return(sess, nil).Once()

		resp, err := r.HandlePostReauth(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(sessions.GetOutput)
		require.True(t, ok)
		assert.Equal(t, sess.AuthenticatedAt, out.Session.AuthenticatedAt)
		assert.Empty(t, out.Session.Token)
	})

	t.Run("a wrong password is refused", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.Password = "wrong"

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "wrong").Return(nil, nil).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})

	t.Run("a code of the authenticator app makes the sign-in recent", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.Code = "123456"
		sess := testhelpers.GetTestSession(t)

		m.mfa.On("Verify", mock.Anything, in.User.ID(), mfa.KindTOTP, "123456").Return(nil).Once()
		m.auth.On("Reauthenticated", mock.Anything, in.Session.ID).Return(sess, nil).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a security key makes the sign-in recent", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.Ceremony = "cer"
		in.Assertion = json.RawMessage(`{"id":"abc"}`)
		sess := testhelpers.GetTestSession(t)

		m.mfa.On("VerifyAssertion", mock.Anything, in.User.ID(), "cer", []byte(`{"id":"abc"}`)).Return(nil).Once()
		m.auth.On("Reauthenticated", mock.Anything, in.Session.ID).Return(sess, nil).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		require.NoError(t, err)
	})

	for name, cause := range map[string]error{
		"another key":         mfa.ErrInvalidCode,
		"an expired ceremony": mfa.ErrNoSuchEnrollment,
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			r, m := getInstance(t)
			in := reauthInput(t)
			in.Ceremony = "cer"
			in.Assertion = json.RawMessage(`{"id":"abc"}`)

			m.mfa.On("VerifyAssertion", mock.Anything, in.User.ID(), "cer", []byte(`{"id":"abc"}`)).Return(cause).Once()

			_, err := r.HandlePostReauth(t.Context(), in)
			restErr, ok := errors.AsType[*resterrors.Error](err)
			require.True(t, ok)
			assert.Equal(t, resterrors.MfaInvalid, restErr.Type)
		})
	}

	t.Run("a wrong code is refused", func(t *testing.T) {
		r, m := getInstance(t)
		in := reauthInput(t)
		in.Code = "000000"

		m.mfa.On("Verify", mock.Anything, in.User.ID(), mfa.KindTOTP, "000000").Return(mfa.ErrInvalidCode).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.MfaInvalid, restErr.Type)
	})
}

func Test_Resource_HandlePostReauthOptions(t *testing.T) {
	t.Run("asks for a key from the session's workspace", func(t *testing.T) {
		r, m := getInstance(t)
		var in sessions.PostReauthOptionsInput
		in.User = testhelpers.GetTestUser(t)
		in.Session = *testhelpers.GetTestSession(t)

		m.mfa.On("StartAssertion", mock.Anything, in.User.ID(), in.Session.Workspace).
			Return(mfa.Assertion{Ceremony: "cer", Options: json.RawMessage(`{"rpId":"x"}`)}, nil).Once()

		resp, err := r.HandlePostReauthOptions(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.AssertionOutput)
		require.True(t, ok)
		assert.Equal(t, "cer", out.Ceremony)
		assert.JSONEq(t, `{"rpId":"x"}`, string(out.Options))
	})

	t.Run("a user without a key gets MfaNotSetUp", func(t *testing.T) {
		r, m := getInstance(t)
		var in sessions.PostReauthOptionsInput
		in.User = testhelpers.GetTestUser(t)
		in.Session = *testhelpers.GetTestSession(t)

		m.mfa.On("StartAssertion", mock.Anything, in.User.ID(), in.Session.Workspace).
			Return(mfa.Assertion{}, mfa.ErrNoFactor).Once()

		_, err := r.HandlePostReauthOptions(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.MfaNotSetUp, restErr.Type)
	})
}

// reauthInput is a re-authentication of the test user's session.
func Test_Resource_HandlePostReauth_AppCode(t *testing.T) {
	appInput := func(t *testing.T) sessions.PostReauthInput {
		t.Helper()
		in := reauthInput(t)
		in.Code = "abc"
		in.CodeVerifier = "verifier"
		return in
	}

	t.Run("the browser's confirmation makes the app session recent from then", func(t *testing.T) {
		r, m := getInstance(t)
		in := appInput(t)
		confirmed := time.Now().Add(-time.Minute)
		sess := testhelpers.GetTestSession(t)
		sess.AuthenticatedAt = confirmed

		m.signin.On("TradeAppReauth", mock.Anything, "abc", "verifier", in.User.ID(), in.Session.Workspace).
			Return(confirmed, nil).Once()
		m.auth.On("AuthenticatedAt", mock.Anything, in.Session.ID, confirmed).Return(sess, nil).Once()

		resp, err := r.HandlePostReauth(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(sessions.GetOutput)
		require.True(t, ok)
		assert.Equal(t, confirmed, out.Session.AuthenticatedAt)
		assert.True(t, authPkg.RecentlyAuthenticated(sess, time.Now()))
		m.mfa.AssertNotCalled(t, "Verify", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		m.auth.AssertNotCalled(t, "Reauthenticated", mock.Anything, mock.Anything)
	})

	t.Run("a refused code is a plain BadAuthentication", func(t *testing.T) {
		// Another user's, another workspace's, a sign-in code, an expired
		// one, or a wrong verifier: the signin package refuses them all
		// alike, and uses the code up.
		r, m := getInstance(t)
		in := appInput(t)
		m.signin.On("TradeAppReauth", mock.Anything, "abc", "verifier", in.User.ID(), in.Session.Workspace).
			Return(time.Time{}, signin.ErrInvalidCode).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
		assert.Equal(t, http.StatusUnauthorized, restErr.Type.GetStatus())
		m.auth.AssertNotCalled(t, "AuthenticatedAt", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("a failure to record the confirmation is an error", func(t *testing.T) {
		r, m := getInstance(t)
		in := appInput(t)
		confirmed := time.Now()
		m.signin.On("TradeAppReauth", mock.Anything, "abc", "verifier", in.User.ID(), in.Session.Workspace).
			Return(confirmed, nil).Once()
		m.auth.On("AuthenticatedAt", mock.Anything, in.Session.ID, confirmed).Return(nil, assert.AnError).Once()

		_, err := r.HandlePostReauth(t.Context(), in)
		require.ErrorIs(t, err, assert.AnError)
	})
}

func reauthInput(t *testing.T) sessions.PostReauthInput {
	t.Helper()
	var in sessions.PostReauthInput
	in.User = testhelpers.GetTestUser(t)
	in.Session = *testhelpers.GetTestSession(t)
	return in
}
