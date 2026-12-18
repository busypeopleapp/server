package auth_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

func TestMiddleware_NoAuthHeader_CallsNext(t *testing.T) {
	m, _ := getInstance(t)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestMiddleware_NoAuthHeader_NoContextEnrichment(t *testing.T) {
	m, _ := getInstance(t)

	var gotSession *repository.Session
	var gotUser users.User
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotSession = authctx.GetSession(r.Context())
		gotUser = authctx.GetUser(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Nil(t, gotSession)
	assert.Nil(t, gotUser)
}

func TestMiddleware_InvalidScheme(t *testing.T) {
	tests := []struct {
		name   string
		header string
	}{
		{"basic auth", "Basic dXNlcjpwYXNz"},
		{"single word", "justoneword"},
		{"empty scheme", " token"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := getInstance(t)

			called := false
			handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
				called = true
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", tt.header)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.False(t, called)
			assertErrorType(t, rec, resterrors.InvalidRequest)
		})
	}
}

func TestMiddleware_ValidBearerToken_CallsNext(t *testing.T) {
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

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	assert.True(t, called)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestMiddleware_ValidBearerToken_EnrichesContext(t *testing.T) {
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

	var gotSession *repository.Session
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotSession = authctx.GetSession(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	require.NotNil(t, gotSession)
	assert.Equal(t, sess.ID, gotSession.ID)
	assert.Equal(t, sess.User, gotSession.User)
}

func TestMiddleware_BearerTokenTrimmed(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{Active: true, ID: sess.User}, nil, nil, nil, nil)
	mk.auth.EXPECT().ParseToken(mock.Anything, "my.session.token").Return(sess, nil)
	mk.users.EXPECT().Get(mock.Anything, sess.User).Return(usr, nil)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer  my.session.token ")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.True(t, called)
}

func TestMiddleware_BearerCaseInsensitive(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{Active: true, ID: sess.User}, nil, nil, nil, nil)
	mk.auth.EXPECT().ParseToken(mock.Anything, "session.token.123").Return(sess, nil)
	mk.users.EXPECT().Get(mock.Anything, sess.User).Return(usr, nil)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "BEARER session.token.123")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.True(t, called)
}

func TestMiddleware_ParseTokenErrors(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		message string
	}{
		{"token invalid", authPkg.ErrTokenInvalid, "invalid token"},
		{"token expired", authPkg.ErrTokenDate, "session has expired"},
		{"invalid session", authPkg.ErrInvalidSession, "token is invalid"},
		{"unknown error", errors.New("something went wrong"), "failed to parse token"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, mk := getInstance(t)

			mk.auth.EXPECT().ParseToken(mock.Anything, "bad.session.token").Return(nil, tt.err)

			called := false
			handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
				called = true
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer bad.session.token")
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			assert.False(t, called)
			assertErrorType(t, rec, resterrors.BadAuthentication)
			assertErrorDetails(t, rec, tt.message)
		})
	}
}

func TestMiddleware_SessionEnded(t *testing.T) {
	m, mk := getInstance(t)

	mk.auth.EXPECT().ParseToken(mock.Anything, "ended.session.token").
		Return(nil, &authPkg.SessionEndedError{Reason: authPkg.EndReasonPasswordChanged})

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer ended.session.token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.False(t, called)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	var body resterrors.Error
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	assert.Equal(t, resterrors.SessionEnded, body.Type)
	require.NotNil(t, body.Data)
	assert.Equal(t, new("password_changed"), body.Data.EndReason)
}

func TestMiddleware_DeactivatedUser(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{ID: types.NewIDV7Random(), User: types.NewIDV7Random()}
	setupAuthenticated(t, mk, sess, users.UserFromDB(&repository.User{ID: sess.User}, nil, nil, nil, nil))

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	assert.False(t, called)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	var body resterrors.Error
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	assert.Equal(t, resterrors.SessionEnded, body.Type)
	require.NotNil(t, body.Data)
	assert.Equal(t, new("account_deactivated"), body.Data.EndReason)
}

func TestMiddleware_GetUserFails_ReturnsServerError(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	mk.auth.EXPECT().ParseToken(mock.Anything, "valid.session.token").Return(sess, nil)
	mk.users.EXPECT().Get(mock.Anything, sess.User).Return(nil, errors.New("db error"))

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.BadAuthentication)
}

func TestGetSession_EmptyContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	assert.Nil(t, authctx.GetSession(req.Context()))
}

func TestGetUser_EmptyContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	assert.Nil(t, authctx.GetUser(req.Context()))
}

// TestGetUser_AuthenticatedContext verifies GetUser returns the user set by the middleware.
func TestGetUser_AuthenticatedContext(t *testing.T) {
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

	var gotUser users.User
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotUser = authctx.GetUser(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	require.NotNil(
		t,
		gotUser,
		"GetUser should return the user set by the middleware",
	)
	assert.Equal(t, usr.ID(), gotUser.ID())
}

func TestGetToken_EmptyContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	assert.Empty(t, authctx.GetToken(req.Context()))
}

func TestGetToken_AuthenticatedContext(t *testing.T) {
	m, mk := getInstance(t)

	sess := &repository.Session{
		ID:   types.NewIDV7Random(),
		User: types.NewIDV7Random(),
	}
	usr := users.UserFromDB(&repository.User{Active: true, ID: sess.User}, nil, nil, nil, nil)
	setupAuthenticated(t, mk, sess, usr)

	var gotToken string
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotToken = authctx.GetToken(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())

	assert.Equal(t, "valid.session.token", gotToken)
}

// --- helpers ---

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) resterrors.Error {
	t.Helper()
	var body resterrors.Error
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

func assertErrorType(t *testing.T, rec *httptest.ResponseRecorder, expected resterrors.ErrorType) {
	t.Helper()
	assert.Equal(t, expected.GetStatus(), rec.Code)
	body := decodeError(t, rec)
	assert.Equal(t, expected, body.Type)
}

func assertErrorDetails(t *testing.T, rec *httptest.ResponseRecorder, details ...string) {
	t.Helper()
	body := decodeError(t, rec)
	assert.Equal(t, details, body.Details)
}
