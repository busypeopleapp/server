package auth_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	authMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/middlewares/auth"
)

func TestMaybeAuthenticatedUser_Check_RestrictedSession(t *testing.T) {
	sess := &repository.Session{
		ID:         types.NewIDV7Random(),
		User:       types.NewIDV7Random(),
		Restricted: db.NullString(authPkg.RestrictedMFAEnrollment),
	}
	usr := users.UserFromDB(
		&repository.User{Active: true, ID: sess.User, Email: "test@example.com"},
		nil,
		nil,
		nil,
		nil,
	)

	t.Run("refused on a route that does not serve it", func(t *testing.T) {
		m, mk := getInstance(t)
		setupAuthenticated(t, mk, sess, usr)

		requireRestError(t, checkThrough(m, false, &auth.AuthenticatedUser{}), resterrors.MfaEnrollmentRequired)
	})

	t.Run("served by a route that allows it", func(t *testing.T) {
		m, mk := getInstance(t)
		setupAuthenticated(t, mk, sess, usr)

		require.NoError(t, checkThrough(m, true, &auth.AuthenticatedUser{}))
	})
}

func TestAuthenticatedInstanceAdmin_Check_SecondFactor(t *testing.T) {
	admin := func(sess *repository.Session) users.User {
		return users.UserFromDB(
			&repository.User{Active: true, ID: sess.User, Email: "admin@example.com", InstanceAdmin: true},
			nil,
			nil,
			nil,
			nil,
		)
	}
	newSession := func(mfa bool) *repository.Session {
		return &repository.Session{ID: types.NewIDV7Random(), User: types.NewIDV7Random(), Mfa: mfa}
	}

	t.Run("a session that passed a second factor reads nothing", func(t *testing.T) {
		m, mk := getMFAInstance(t)
		sess := newSession(true)
		setupAuthenticated(t, mk, sess, admin(sess))

		require.NoError(t, checkThrough(m, false, &auth.AuthenticatedInstanceAdmin{}))
	})

	t.Run("passes while the instance does not require one", func(t *testing.T) {
		m, mk := getMFAInstance(t)
		sess := newSession(false)
		setupAuthenticated(t, mk, sess, admin(sess))
		mk.mfa.On("RequiredForInstanceAdmins", mock.Anything).Return(false, nil).Once()

		require.NoError(t, checkThrough(m, false, &auth.AuthenticatedInstanceAdmin{}))
	})

	t.Run("an admin with a factor signs in again with it", func(t *testing.T) {
		m, mk := getMFAInstance(t)
		sess := newSession(false)
		setupAuthenticated(t, mk, sess, admin(sess))
		mk.mfa.On("RequiredForInstanceAdmins", mock.Anything).Return(true, nil).Once()
		mk.mfa.On("HasFactor", mock.Anything, sess.User).Return(true, nil).Once()

		requireRestError(t, checkThrough(m, false, &auth.AuthenticatedInstanceAdmin{}), resterrors.MfaRequired)
	})

	t.Run("an admin without a factor adds one first", func(t *testing.T) {
		m, mk := getMFAInstance(t)
		sess := newSession(false)
		setupAuthenticated(t, mk, sess, admin(sess))
		mk.mfa.On("RequiredForInstanceAdmins", mock.Anything).Return(true, nil).Once()
		mk.mfa.On("HasFactor", mock.Anything, sess.User).Return(false, nil).Once()

		requireRestError(
			t,
			checkThrough(m, false, &auth.AuthenticatedInstanceAdmin{}),
			resterrors.MfaEnrollmentRequired,
		)
	})

	t.Run("an unreadable policy fails closed", func(t *testing.T) {
		m, mk := getMFAInstance(t)
		sess := newSession(false)
		setupAuthenticated(t, mk, sess, admin(sess))
		mk.mfa.On("RequiredForInstanceAdmins", mock.Anything).Return(false, errors.New("boom")).Once()

		requireRestError(t, checkThrough(m, false, &auth.AuthenticatedInstanceAdmin{}), resterrors.MfaRequired)
	})

	t.Run("other users' routes are not affected", func(t *testing.T) {
		m, mk := getMFAInstance(t)
		sess := newSession(false)
		setupAuthenticated(t, mk, sess, admin(sess))
		mk.mfa.On("RequiredForInstanceAdmins", mock.Anything).Return(true, nil).Once()
		mk.mfa.On("HasFactor", mock.Anything, sess.User).Return(true, nil).Once()

		require.NoError(t, checkThrough(m, false, &auth.AuthenticatedUser{}))
	})
}

// checker is an auth input.
type checker interface {
	Check(r *http.Request) error
}

// checkThrough runs the input's check behind the middleware, on a route
// that serves restricted sessions or not, for an authenticated request.
func checkThrough(m *auth.Middleware, allowRestricted bool, in checker) error {
	var checkErr error
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		r = r.WithContext(route.WithAllowRestrictedSession(r.Context(), allowRestricted))
		checkErr = in.Check(r)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), authenticatedRequest())
	return checkErr
}

// getMFAInstance is getInstance without a default for the instance admins'
// second factor policy.
func getMFAInstance(t *testing.T) (*auth.Middleware, *mocks) {
	t.Helper()
	mk := &mocks{
		auth:         authMocks.NewAuth(t),
		users:        authMocks.NewUsers(t),
		integrations: authMocks.NewIntegrations(t),
		mfa:          authMocks.NewMFA(t),
	}
	return auth.New(mk.auth, mk.users, mk.integrations, mk.mfa, zap.NewNop()), mk
}
