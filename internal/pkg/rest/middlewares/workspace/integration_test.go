package workspace_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// integrationContext is the context of a request an integration of the
// workspace makes, on a route declaring scope.
func integrationContext(t *testing.T, ws types.IDV7, scope route.Scope) (context.Context, integrations.Access) {
	t.Helper()
	a := integrations.Access{
		Integration: types.NewIDV7Random(),
		Workspace:   ws,
		Bot:         types.NewIDV7Random(),
		Scopes:      []integrations.Scope{integrations.ScopeChatsRead},
	}
	ctx := integrations.WithAccess(t.Context(), a)
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, a.Bot))
	return route.WithScopeContext(ctx, scope), a
}

func TestMiddleware_Integration_TokenNamesTheWorkspace(t *testing.T) {
	wsID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t, wsID.String(), "my-workspace")

	t.Run("without a header, the token's workspace", func(t *testing.T) {
		m, mk := getInstance(t)
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(ws, nil).Once()
		ctx, _ := integrationContext(t, wsID, "chats:read")

		var got wsPkg.Workspace
		handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = workspace.GetWorkspace(r.Context())
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
		require.NotNil(t, got)
		assert.Equal(t, wsID, got.ID())
	})

	t.Run("the same workspace in the header", func(t *testing.T) {
		m, mk := getInstance(t)
		mk.ws.EXPECT().Get(mock.Anything, wsID).Return(ws, nil).Once()
		ctx, _ := integrationContext(t, wsID, "chats:read")

		called := false
		handler := m.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
		req := requestWithWorkspaceHeader(wsID.String()).WithContext(ctx)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		assert.True(t, called)
	})

	t.Run("another workspace in the header is refused", func(t *testing.T) {
		m, _ := getInstance(t)
		ctx, _ := integrationContext(t, wsID, "chats:read")

		called := false
		handler := m.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, requestWithWorkspaceHeader(types.NewIDV7Random().String()).WithContext(ctx))
		assert.False(t, called)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestInputs_Integration(t *testing.T) {
	t.Run("a member input passes with the route's scope", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		ctx, a := integrationContext(t, ws.ID(), "chats:read")
		ws.EXPECT().IsMember(mock.Anything, a.Bot).Return(true, nil)
		ctx = workspace.WithWorkspace(ctx, ws)

		var u workspace.AuthenticatedWorkspaceUser
		require.NoError(t, u.Check(httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)))
		assert.Equal(t, a.Bot, u.User.ID())
	})

	t.Run("a member input refuses a route without its scope", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		ctx, _ := integrationContext(t, ws.ID(), "chats:write")
		ctx = workspace.WithWorkspace(ctx, ws)

		var u workspace.AuthenticatedWorkspaceUser
		assertIntegrationScope(t, u.Check(httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)), "chats:write")
	})

	t.Run("the admin input always refuses", func(t *testing.T) {
		ws := testhelpers.GetTestWorkspace(t)
		ctx, _ := integrationContext(t, ws.ID(), route.ScopeAnyIntegration)
		ctx = workspace.WithWorkspace(ctx, ws)
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)

		var admin workspace.AuthenticatedWorkspaceAdmin
		assertIntegrationScope(t, admin.Check(req))
	})
}

// assertIntegrationScope asserts an IntegrationScope error with details.
func assertIntegrationScope(t *testing.T, err error, details ...string) {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, resterrors.IntegrationScope, restErr.Type)
	if len(details) == 0 {
		details = nil
	}
	assert.Equal(t, details, restErr.Details)
}
