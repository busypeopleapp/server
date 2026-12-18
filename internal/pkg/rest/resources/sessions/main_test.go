package sessions_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/resources/sessions"
	"busypeople.tech/server/internal/pkg/signin"
	dbMocks "busypeople.tech/server/testhelpers/mocks/internals/db"
	sessionsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/sessions"
)

type mocks struct {
	auth       *sessionsMocks.Auth
	mfa        *sessionsMocks.MFA
	users      *sessionsMocks.Users
	wsSettings *sessionsMocks.WorkspaceSettings
	signin     *sessionsMocks.SignIn
	db         *dbMocks.Handler
}

func getInstance(t testing.TB) (*sessions.Resources, *mocks) {
	t.Helper()

	m := mocks{
		auth:       sessionsMocks.NewAuth(t),
		mfa:        sessionsMocks.NewMFA(t),
		users:      sessionsMocks.NewUsers(t),
		wsSettings: sessionsMocks.NewWorkspaceSettings(t),
		signin:     sessionsMocks.NewSignIn(t),
		db:         dbMocks.NewHandler(t),
	}

	defaultSignIn(m.signin)

	t.Cleanup(func() {
		m.auth.AssertExpectations(t)
		m.mfa.AssertExpectations(t)
		m.db.AssertExpectations(t)
	})

	return sessions.New(m.auth, m.mfa, m.users, m.wsSettings, m.signin, m.db, zap.NewNop()), &m
}

// defaultSignIn names the providers' methods, lets passwords in and
// passes the sessions' checks, unless a test resets m.signin.ExpectedCalls.
func defaultSignIn(s *sessionsMocks.SignIn) {
	s.EXPECT().MethodName(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, method string) (string, bool) {
			return signin.ProviderName(method), signin.KnownProvider(method)
		}).Maybe()
	s.EXPECT().PasswordAllowed(mock.Anything, mock.Anything).Return(true, nil).Maybe()
	s.EXPECT().LDAPSignIn(mock.Anything, mock.Anything).Return(signin.SignedIn{}, signin.ErrNoLDAP).Maybe()
	s.EXPECT().ReauthLDAP(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, signin.ErrNotAllowed).Maybe()
	s.EXPECT().CheckSession(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
}
