package auth_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/users"
	authMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/auth"
)

type mocks struct {
	auth         *authMocks.Auth
	users        *authMocks.Users
	integrations *authMocks.Integrations
	mfa          *authMocks.MFA
}

func getInstance(t testing.TB) (*auth.Middleware, *mocks) {
	t.Helper()

	a := authMocks.NewAuth(t)
	u := authMocks.NewUsers(t)
	in := authMocks.NewIntegrations(t)
	mf := authMocks.NewMFA(t)
	// Instance admins need no second factor unless a test says otherwise.
	mf.On("RequiredForInstanceAdmins", mock.Anything).Return(false, nil).Maybe()

	m := auth.New(a, u, in, mf, zap.NewNop())

	return m, &mocks{
		auth:         a,
		users:        u,
		integrations: in,
		mfa:          mf,
	}
}

// setupAuthenticated configures mocks for a successful authentication flow.
// The returned handler chain expects a "Bearer valid.session.token" Authorization header.
func setupAuthenticated(t *testing.T, mk *mocks, sess *repository.Session, usr users.User) {
	t.Helper()
	mk.auth.EXPECT().ParseToken(mock.Anything, "valid.session.token").Return(sess, nil)
	mk.users.EXPECT().Get(mock.Anything, sess.User).Return(usr, nil)
}

func authenticatedRequest() *http.Request {
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer valid.session.token")
	return req
}
