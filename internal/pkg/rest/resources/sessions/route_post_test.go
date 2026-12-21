package sessions_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePost(t *testing.T) {
	t.Run("signs in a workspace that allows the email", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(true, nil).Once()
		m.mfa.On("SignIn", mock.Anything, pending(usr, ws.NullID()), "").Return(mfa.Outcome{}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.MethodPassword,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePost(t.Context(), postInput(ws))
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		assert.Equal(t, "jwt", out.Session.Token)
		assert.Equal(t, "password", out.Session.Method)
		assert.Equal(t, sess.Created, out.Session.AuthenticatedAt)
	})

	t.Run("keeps the app's device name, cleaned, and never refuses the sign-in for it", func(t *testing.T) {
		for header, want := range map[string]string{
			"Julien's MacBook Pro":             "Julien's MacBook Pro",
			"":                                 "",
			"   ":                              "",
			"\x00\x1b\x7f":                     "",
			"  Work\x00 laptop ":               "Work laptop",
			strings.Repeat("é", 100):           strings.Repeat("é", authPkg.MaxDeviceName),
			"Julien%E2%80%99s%20MacBook%20Pro": "Julien\u2019s MacBook Pro",
		} {
			r, m := getInstance(t)
			usr := testhelpers.GetTestUser(t)
			ws := testhelpers.GetTestWorkspace(t)
			sess := testhelpers.GetTestSession(t)
			if want != "" {
				sess.DeviceName = db.FromString(want)
			}

			m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
			m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(true, nil).Once()
			m.mfa.On("SignIn", mock.Anything, pending(usr, ws.NullID()), "").Return(mfa.Outcome{}, nil).Once()
			m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
				Device: authPkg.Device{
					Client: authPkg.Client{Kind: authPkg.ClientKindDesktop, Version: "1.4.2"},
					Name:   want,
				},
				User:      usr,
				Workspace: ws.NullID(),
				Method:    authPkg.MethodPassword,
			}).Return(sess, nil).Once()
			m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

			in := postInput(ws)
			in.Client, in.Device = "desktop/1.4.2", header
			resp, err := r.HandlePost(t.Context(), in)
			require.NoError(t, err, header)
			assert.Equal(t, http.StatusCreated, resp.StatusCode)
			out, ok := resp.Response.(sessions.PostOutput)
			require.True(t, ok)
			if want == "" {
				assert.Nil(t, out.Session.DeviceName, header)
			} else {
				assert.Equal(t, new(want), out.Session.DeviceName, header)
			}
			assert.Nil(t, out.Session.Name, "the device's name is not the session's")
		}
	})

	t.Run("an invited account not activated yet is a bad authentication, as a wrong password", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(nil, authPkg.ErrNotValidatedYet).Once()

		_, err := r.HandlePost(t.Context(), postInput(ws))
		requireRestError(t, err, resterrors.BadAuthentication)
	})

	t.Run("signs in without a workspace with no domain check", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		sess := testhelpers.GetTestAdminSession(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.mfa.On("SignIn", mock.Anything, pending(usr, types.NullIDV7{}), "").Return(mfa.Outcome{}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Method: authPkg.MethodPassword,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePost(t.Context(), postInput(nil))
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("asks a user with a second factor for it", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		expires := time.Now().Add(mfa.ChallengeTTL)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(true, nil).Once()
		m.mfa.On("SignIn", mock.Anything, pending(usr, ws.NullID()), "").Return(mfa.Outcome{
			Challenge: &mfa.Challenge{
				Token:        "chal",
				Expires:      expires,
				AttemptsLeft: mfa.ChallengeAttempts,
				Factors:      []string{mfa.KindTOTP, mfa.KindWebAuthn, mfa.KindRecoveryCode},
				WebAuthn:     json.RawMessage(`{"rpId":"app.example.com"}`),
			},
		}, nil).Once()
		m.mfa.On("TrustDays", mock.Anything, ws.ID()).Return(int64(30), nil).Once()

		resp, err := r.HandlePost(t.Context(), postInput(ws))
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		assert.Nil(t, out.Session)
		require.NotNil(t, out.MFA)
		assert.Equal(t, "chal", out.MFA.Challenge)
		assert.Equal(t, expires, out.MFA.Expires)
		assert.Equal(t, mfa.ChallengeAttempts, out.MFA.AttemptsLeft)
		assert.Equal(t, []string{mfa.KindTOTP, mfa.KindWebAuthn, mfa.KindRecoveryCode}, out.MFA.Factors)
		assert.Equal(t, int64(30), out.MFA.TrustDays)
		assert.JSONEq(t, `{"rpId":"app.example.com"}`, string(out.MFA.WebAuthn))
	})

	t.Run("a trusted browser skips the second factor and gets a new token", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)
		device := mfa.Device{Token: "new-device", Expires: time.Now().Add(24 * time.Hour)}
		in := postInput(ws)
		in.DeviceToken = "old-device"

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(true, nil).Once()
		m.mfa.On("SignIn", mock.Anything, pending(usr, ws.NullID()), "old-device").
			Return(mfa.Outcome{MFA: true, Device: device}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.MethodPassword, MFA: true,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePost(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		require.NotNil(t, out.Device)
		assert.Equal(t, "new-device", out.Device.Token)
	})

	t.Run("restricts the session when a second factor must be added", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)
		sess.Restricted = db.NullString(authPkg.RestrictedMFAEnrollment)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(true, nil).Once()
		m.mfa.On("SignIn", mock.Anything, pending(usr, ws.NullID()), "").
			Return(mfa.Outcome{EnrollmentRequired: true}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device:     authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:       usr,
			Workspace:  ws.NullID(),
			Method:     authPkg.MethodPassword,
			Restricted: authPkg.RestrictedMFAEnrollment,
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePost(t.Context(), postInput(ws))
		require.NoError(t, err)
		out, ok := resp.Response.(sessions.PostOutput)
		require.True(t, ok)
		require.NotNil(t, out.Session.Restricted)
		assert.Equal(t, authPkg.RestrictedMFAEnrollment, *out.Session.Restricted)
	})

	t.Run("fails when the second factor policy cannot be read", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.mfa.On("SignIn", mock.Anything, pending(usr, types.NullIDV7{}), "").
			Return(mfa.Outcome{}, errors.New("boom")).Once()

		_, err := r.HandlePost(t.Context(), postInput(nil))
		require.Error(t, err)
	})

	t.Run("wrong credentials never reach the domain check", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(nil, nil).Once()

		_, err := r.HandlePost(t.Context(), postInput(ws))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.BadAuthentication, restErr.Type)
	})

	t.Run("refuses an email outside the workspace's domains", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").Return(false, nil).Once()

		_, err := r.HandlePost(t.Context(), postInput(ws))
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.EmailDomainNotAllowed, restErr.Type)
	})

	t.Run("fails when the domains cannot be read", func(t *testing.T) {
		r, m := getInstance(t)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.auth.On("Classic", mock.Anything, "foo@bar.com", "secret").Return(usr, nil).Once()
		m.wsSettings.On("EmailAllowed", mock.Anything, ws.ID(), "foo@bar.com").
			Return(false, errors.New("boom")).Once()

		_, err := r.HandlePost(t.Context(), postInput(ws))
		require.Error(t, err)
		_, isRest := errors.AsType[*resterrors.Error](err)
		assert.False(t, isRest)
	})
}

// pending is the sign-in of usr with a password, in ws.
func pending(usr users.User, ws types.NullIDV7) mfa.Pending {
	return mfa.Pending{User: usr.ID(), Workspace: ws, Method: string(authPkg.MethodPassword)}
}

// postInput signs foo@bar.com in, in ws when not nil.
func postInput(ws wsPkg.Workspace) sessions.PostInput {
	in := sessions.PostInput{Email: "foo@bar.com", Password: "secret"}
	if ws != nil {
		in.OptionalWorkspace = workspace.OptionalWorkspace{WorkspaceID: ws.ID(), Workspace: ws}
	}
	return in
}
