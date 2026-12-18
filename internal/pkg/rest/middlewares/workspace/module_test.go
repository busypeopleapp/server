package workspace_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestMiddleware_NoHeader_CallsNext(t *testing.T) {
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

func TestMiddleware_NoHeader_NoWorkspaceInContext(t *testing.T) {
	m, _ := getInstance(t)

	var gotWS wsPkg.Workspace
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotWS = workspace.GetWorkspace(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Nil(t, gotWS)
}

func TestMiddleware_InvalidID_ReturnsBadRequest(t *testing.T) {
	m, _ := getInstance(t)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, requestWithWorkspaceHeader("not-a-uuid"))

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.BadRequest)
}

func TestMiddleware_ValidID_SetsWorkspaceInContext(t *testing.T) {
	m, mk := getInstance(t)

	wsID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t, wsID.String(), "my-workspace")

	mk.ws.EXPECT().Get(mock.Anything, wsID).Return(ws, nil)

	var gotWS wsPkg.Workspace
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotWS = workspace.GetWorkspace(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, requestWithWorkspaceHeader(wsID.String()))

	require.NotNil(t, gotWS)
	assert.Equal(t, wsID, gotWS.ID())
	assert.Equal(t, "my-workspace", gotWS.Slug())
}

func TestMiddleware_ValidID_TrimsWhitespace(t *testing.T) {
	m, mk := getInstance(t)

	wsID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t, wsID.String(), "my-workspace")

	mk.ws.EXPECT().Get(mock.Anything, wsID).Return(ws, nil)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, requestWithWorkspaceHeader("  "+wsID.String()+"  "))

	assert.True(t, called)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestMiddleware_NotFoundID_ReturnsNotFound(t *testing.T) {
	m, mk := getInstance(t)

	wsID := types.NewIDV7Random()

	mk.ws.EXPECT().Get(mock.Anything, wsID).Return(nil, wsPkg.ErrNoSuchWorkspace)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, requestWithWorkspaceHeader(wsID.String()))

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.NotFound)
}

func TestMiddleware_StoreError_ReturnsServerError(t *testing.T) {
	m, mk := getInstance(t)

	wsID := types.NewIDV7Random()

	mk.ws.EXPECT().Get(mock.Anything, wsID).Return(nil, errors.New("redis down"))

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, requestWithWorkspaceHeader(wsID.String()))

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.Server)
}

func TestMiddleware_SessionOfTheWorkspace_SetsWorkspaceInContext(t *testing.T) {
	m, mk := getInstance(t)

	wsID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t, wsID.String(), "my-workspace")
	mk.ws.EXPECT().Get(mock.Anything, wsID).Return(ws, nil)

	var gotWS wsPkg.Workspace
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotWS = workspace.GetWorkspace(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(
		rec,
		withSession(requestWithWorkspaceHeader(wsID.String()), types.NullIDV7{IDV7: wsID, Valid: true}),
	)

	require.NotNil(t, gotWS)
	assert.Equal(t, wsID, gotWS.ID())
}

func TestMiddleware_SessionOfAnotherWorkspace_ReturnsMismatch(t *testing.T) {
	m, _ := getInstance(t)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	req := withSession(
		requestWithWorkspaceHeader(types.NewIDV7Random().String()),
		types.NullIDV7{IDV7: types.NewIDV7Random(), Valid: true},
	)
	handler.ServeHTTP(rec, req)

	assert.False(t, called)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assertErrorType(t, rec, resterrors.SessionWrongWorkspace)
}

func TestMiddleware_SessionOutsideWorkspaces_ReturnsMismatch(t *testing.T) {
	m, _ := getInstance(t)

	called := false
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, withSession(requestWithWorkspaceHeader(types.NewIDV7Random().String()), types.NullIDV7{}))

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.SessionWrongWorkspace)
}

func TestMiddleware_SessionWithoutHeader_CallsNextWithoutWorkspace(t *testing.T) {
	m, _ := getInstance(t)

	called := false
	var gotWS wsPkg.Workspace
	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		called = true
		gotWS = workspace.GetWorkspace(r.Context())
	}))

	rec := httptest.NewRecorder()
	req := withSession(
		httptest.NewRequest(http.MethodGet, "/", nil),
		types.NullIDV7{IDV7: types.NewIDV7Random(), Valid: true},
	)
	handler.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Nil(t, gotWS)
}

func TestGetWorkspace_EmptyContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	assert.Nil(t, workspace.GetWorkspace(req.Context()))
}

// --- helpers ---

func assertErrorType(t *testing.T, rec *httptest.ResponseRecorder, expected resterrors.ErrorType) {
	t.Helper()
	assert.Equal(t, expected.GetStatus(), rec.Code)
	var body resterrors.Error
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, expected, body.Type)
}

// withSession returns the request with a session opened in the given workspace.
func withSession(req *http.Request, ws types.NullIDV7) *http.Request {
	return req.WithContext(authctx.WithSession(req.Context(), &repository.Session{
		ID:        types.NewIDV7Random(),
		User:      types.NewIDV7Random(),
		Workspace: ws,
	}))
}
