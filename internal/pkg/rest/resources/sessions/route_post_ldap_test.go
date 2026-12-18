package sessions_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	sessionsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/sessions"
)

func Test_Resource_HandlePost_LDAP(t *testing.T) {
	method := "ldap:" + types.NewIDV7Random().String()

	t.Run("a directory password signs in, the second factor required", func(t *testing.T) {
		r, m := getInstance(t)
		withoutLDAP(m.signin)
		usr := testhelpers.GetTestUser(t)
		ws := testhelpers.GetTestWorkspace(t)
		sess := testhelpers.GetTestSession(t)

		m.signin.EXPECT().LDAPSignIn(mock.Anything, mock.MatchedBy(func(p signin.LDAPParams) bool {
			return p.Workspace == ws.ID() && p.Email == "foo@bar.com" && p.Password == "secret"
		})).Return(signin.SignedIn{User: usr, Workspace: ws.ID(), Provider: method}, nil).Once()
		m.mfa.On("SignIn", mock.Anything, mfa.Pending{User: usr.ID(), Workspace: ws.NullID(), Method: method}, "").
			Return(mfa.Outcome{}, nil).Once()
		m.auth.On("CreateSession", mock.Anything, authPkg.CreateSessionParams{
			Device: authPkg.Device{Client: authPkg.Client{Kind: authPkg.ClientKindUnknown}},
			User:   usr, Workspace: ws.NullID(), Method: authPkg.Method(method),
		}).Return(sess, nil).Once()
		m.auth.On("CreateToken", mock.Anything, sess).Return("jwt", nil).Once()

		resp, err := r.HandlePost(t.Context(), postInput(ws))
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"a wrong password":           {err: signin.ErrBadCredentials, want: resterrors.BadAuthentication},
		"an account that cannot":     {err: &signin.FlowError{Code: signin.ErrorUnknownAccount}, want: resterrors.BadAuthentication},
		"an invitation not accepted": {err: &signin.FlowError{Code: signin.ErrorAccountNotActivated}, want: resterrors.AccountNotActivated},
		"an email domain refused":    {err: &signin.FlowError{Code: signin.ErrorEmailDomainNotAllowed}, want: resterrors.EmailDomainNotAllowed},
		"a connection turned off":    {err: signin.ErrNotAllowed, want: resterrors.SignInMethodRevoked},
		"too many attempts":          {err: signin.ErrTooManyAttempts, want: resterrors.RateLimit},
		"a directory out of reach":   {err: signin.ErrDirectoryUnavailable, want: resterrors.DirectoryUnavailable},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			r, m := getInstance(t)
			withoutLDAP(m.signin)
			ws := testhelpers.GetTestWorkspace(t)
			m.signin.EXPECT().LDAPSignIn(mock.Anything, mock.Anything).Return(signin.SignedIn{}, tc.err).Once()

			_, err := r.HandlePost(t.Context(), postInput(ws))
			requireRestError(t, err, tc.want)
		})
	}

	t.Run("a connection needs a workspace", func(t *testing.T) {
		r, _ := getInstance(t)
		in := postInput(nil)
		id := types.NewIDV7Random()
		in.Connection = types.NewNullIDV7FromIDV7(&id)
		_, err := r.HandlePost(t.Context(), in)
		requireRestError(t, err, resterrors.BadAuthentication)
	})
}

func Test_Resource_HandlePostReauth_LDAP(t *testing.T) {
	for name, tc := range map[string]struct {
		ok   bool
		err  error
		want resterrors.ErrorType
	}{
		"a wrong directory password": {want: resterrors.BadAuthentication},
		"too many attempts":          {err: signin.ErrTooManyAttempts, want: resterrors.RateLimit},
		"a directory out of reach":   {err: signin.ErrDirectoryUnavailable, want: resterrors.DirectoryUnavailable},
		"the directory password":     {ok: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			withoutLDAP(m.signin)
			in := reauthInput(t)
			in.Password = "secret"
			in.Session.Method = "ldap:" + types.NewIDV7Random().String()
			m.signin.EXPECT().
				ReauthLDAP(mock.Anything, in.User.ID(), in.Session.Workspace, in.Session.Method, "secret").
				Return(tc.ok, tc.err).
				Once()
			if tc.ok {
				m.auth.On("Reauthenticated", mock.Anything, in.Session.ID).
					Return(testhelpers.GetTestSession(t), nil).
					Once()
			}

			_, err := r.HandlePostReauth(t.Context(), in)
			if tc.ok {
				require.NoError(t, err)
				return
			}
			requireRestError(t, err, tc.want)
		})
	}
}

// withoutLDAP drops the LDAP answers of defaultSignIn, for a test to set
// its own.
func withoutLDAP(s *sessionsMocks.SignIn) {
	calls := s.ExpectedCalls[:0]
	for _, c := range s.ExpectedCalls {
		if c.Method != "LDAPSignIn" && c.Method != "ReauthLDAP" {
			calls = append(calls, c)
		}
	}
	s.ExpectedCalls = calls
}
