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
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePostMFA(t *testing.T) {
	t.Run("keeps the app's device name", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindTOTP, "123456").
			Return(pending(usr, ws.NullID()), nil).Once()
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindDesktop}, Name: "Work laptop"},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.MethodPassword, MFA: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		in := mfaInput(mfa.KindTOTP, "123456")
		in.Client, in.Device = "desktop", " Work laptop\n"
		_, err := r.HandlePostMFA(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a right code opens a session that passed the second factor", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindTOTP, "123456").
			Return(pending(usr, ws.NullID()), nil).Once()
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.MethodPassword, MFA: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePostMFA(t.Context(), mfaInput(mfa.KindTOTP, "123456"))
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		assert.Equal(t, "jwt", out.Session.Token)
		assert.Nil(t, out.Device)
	})

	t.Run("a security key answers with its assertion", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)
		in := mfaInput(mfa.KindWebAuthn, "")
		in.Assertion = json.RawMessage(`{"id":"abc"}`)

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindWebAuthn, `{"id":"abc"}`).
			Return(pending(usr, types.NullIDV7{}), nil).Once()
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Method: authPkg.MethodPassword, MFA: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePostMFA(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("trusts the browser in the workspace when asked", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)
		device := mfa.Device{Token: "device", Expires: time.Now().Add(24 * time.Hour)}
		in := mfaInput(mfa.KindRecoveryCode, "abcde-fghij")
		in.TrustBrowser = true
		in.UserAgent = "Firefox"

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindRecoveryCode, "abcde-fghij").
			Return(pending(usr, ws.NullID()), nil).Once()
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		m.mfa.On("TrustBrowser", mock.Anything, usr.ID(), ws.ID(), "Firefox").Return(device, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}, UserAgent: "Firefox"},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.MethodPassword, MFA: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePostMFA(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		require.NotNil(t, out.Device)
		assert.Equal(t, device.Token, out.Device.Token)
		assert.Equal(t, device.Expires, out.Device.Expires)
	})

	t.Run("no browser is trusted outside a workspace", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestSession(t)
		in := mfaInput(mfa.KindTOTP, "123456")
		in.TrustBrowser = true

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindTOTP, "123456").
			Return(pending(usr, types.NullIDV7{}), nil).Once()
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Method: authPkg.MethodPassword, MFA: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePostMFA(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		assert.Nil(t, out.Device)
	})

	t.Run("a skipped second factor neither counts nor trusts the browser", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)
		in := mfaInput(mfa.KindSkip, "")
		in.TrustBrowser = true

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindSkip, "").
			Return(pending(usr, ws.NullID()), nil).Once()
		m.users.On("Get", mock.Anything, usr.ID()).Return(usr, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.MethodPassword,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		_, err := r.HandlePostMFA(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a wrong code tells the attempts left", func(t *testing.T) {
		r, m := getInstance(t)

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindTOTP, "000000").
			Return(mfa.Pending{}, &mfa.InvalidAttemptError{AttemptsLeft: 3}).Once()

		_, err := r.HandlePostMFA(t.Context(), mfaInput(mfa.KindTOTP, "000000"))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.MfaInvalid, restErr.Type)
		require.NotNil(t, restErr.Data)
		assert.Equal(t, new(3), restErr.Data.AttemptsLeft)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"an expired challenge":    {err: mfa.ErrChallengeExpired, want: resterrors.MfaChallengeExpired},
		"too many wrong codes":    {err: mfa.ErrTooManyAttempts, want: resterrors.MfaTooManyAttempts},
		"a skip that is not okay": {err: mfa.ErrSkipNotAllowed, want: resterrors.InvalidRequest},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)

			m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindTOTP, "123456").
				Return(mfa.Pending{}, tc.err).Once()

			_, err := r.HandlePostMFA(t.Context(), mfaInput(mfa.KindTOTP, "123456"))
			restErr, ok := errors.AsType[*resterrors.Error](err)
			require.True(t, ok)
			assert.Equal(t, tc.want, restErr.Type)
		})
	}

	t.Run("other failures are not REST errors", func(t *testing.T) {
		r, m := getInstance(t)

		m.mfa.On("PassChallenge", mock.Anything, "chal", mfa.KindTOTP, "123456").
			Return(mfa.Pending{}, errors.New("boom")).Once()

		_, err := r.HandlePostMFA(t.Context(), mfaInput(mfa.KindTOTP, "123456"))
		require.Error(t, err)
		_, isRest := errors.AsType[*resterrors.Error](err)
		assert.False(t, isRest)
	})
}

// mfaInput answers the challenge chal with factor and code.
func mfaInput(factor, code string) sessions.PostMFAInput {
	return sessions.PostMFAInput{Challenge: "chal", Factor: factor, Code: code}
}
