package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

func TestMaybeAuthenticatedUser_Check_NoAuth(t *testing.T) {
	var u auth.MaybeAuthenticatedUser
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	err := u.Check(req)

	require.NoError(t, err)
	assert.True(t, u.Session.ID.Zero(), "session should be zero when unauthenticated")
	assert.Nil(t, u.User, "user should be nil when unauthenticated")
}

func TestMaybeAuthenticatedUser_Check_WithAuth(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{
		Active: true,
		ID:     sess.User,
		Email:  "test@example.com",
	}, nil, nil, nil, nil)
	setupAuthenticated(t, mk, sess, usr)

	var checkErr error
	var u auth.MaybeAuthenticatedUser
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		checkErr = u.Check(r)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	require.NoError(t, checkErr)
	assert.Equal(t, sess.ID, u.Session.ID)
	assert.Equal(t, usr.ID(), u.User.ID())
}

func TestAuthenticatedUser_Check_NoSession(t *testing.T) {
	var u auth.AuthenticatedUser
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	err := u.Check(req)

	requireRestError(t, err, resterrors.Forbidden)
}

func TestAuthenticatedUser_Check_Valid(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{
		Active: true,
		ID:     sess.User,
		Email:  "test@example.com",
	}, nil, nil, nil, nil)
	setupAuthenticated(t, mk, sess, usr)

	var checkErr error
	var u auth.AuthenticatedUser
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		checkErr = u.Check(r)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	require.NoError(t, checkErr)
	assert.Equal(t, sess.ID, u.Session.ID)
	assert.Equal(t, usr.ID(), u.User.ID())
}

func TestAuthenticatedInstanceAdmin_Check_NoSession(t *testing.T) {
	var u auth.AuthenticatedInstanceAdmin
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	err := u.Check(req)

	requireRestError(t, err, resterrors.Forbidden)
}

func TestAuthenticatedInstanceAdmin_Check_Admin(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{
		Active:        true,
		ID:            sess.User,
		Email:         "admin@example.com",
		InstanceAdmin: true,
	}, nil, nil, nil, nil)
	setupAuthenticated(t, mk, sess, usr)

	var checkErr error
	var u auth.AuthenticatedInstanceAdmin
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		checkErr = u.Check(r)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	require.NoError(t, checkErr)
	assert.Equal(t, sess.ID, u.Session.ID)
	assert.True(t, u.User.InstanceAdmin())
}

func TestAuthenticatedInstanceAdmin_Check_NotAdmin(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{
		Active:        true,
		ID:            sess.User,
		Email:         "user@example.com",
		InstanceAdmin: false,
	}, nil, nil, nil, nil)
	setupAuthenticated(t, mk, sess, usr)

	var checkErr error
	var u auth.AuthenticatedInstanceAdmin
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		checkErr = u.Check(r)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	requireRestError(t, checkErr, resterrors.Forbidden)
}

// requireRestError asserts that err is a *resterrors.Error with the given type.
func requireRestError(t *testing.T, err error, expected resterrors.ErrorType) {
	t.Helper()
	require.Error(t, err)
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, expected, restErr.Type)
}
