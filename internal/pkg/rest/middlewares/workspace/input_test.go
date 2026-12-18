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
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// --- OptionalWorkspace ---

func TestOptionalWorkspace_Check_NoWorkspace(t *testing.T) {
	var u workspace.OptionalWorkspace
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	err := u.Check(req)

	require.NoError(t, err)
	assert.Nil(t, u.Workspace)
}

func TestOptionalWorkspace_Check_WithWorkspace(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)

	var u workspace.OptionalWorkspace
	ctx := workspace.WithWorkspace(context.Background(), ws)
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	require.NoError(t, err)
	require.NotNil(t, u.Workspace)
	assert.Equal(t, ws.ID(), u.Workspace.ID())
	assert.Equal(t, ws.ID(), u.WorkspaceID)
}

// --- ValidWorkspace ---

func TestValidWorkspace_Check_NoWorkspace(t *testing.T) {
	var u workspace.ValidWorkspace
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	err := u.Check(req)

	requireRestError(t, err, resterrors.NotFound)
}

func TestValidWorkspace_Check_WithWorkspace(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)

	var u workspace.ValidWorkspace
	ctx := workspace.WithWorkspace(context.Background(), ws)
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	require.NoError(t, err)
	require.NotNil(t, u.Workspace)
	assert.Equal(t, ws.ID(), u.Workspace.ID())
	// The outer (validated) WorkspaceID must be populated too — otherwise
	// the `required` tag on the field reports the workspace as missing
	// even though the middleware resolved it.
	assert.Equal(t, ws.ID(), u.WorkspaceID)
}

func TestValidWorkspace_Check_States(t *testing.T) {
	const (
		read     = http.MethodGet
		write    = http.MethodPost
		readOnly = repository.WorkspaceStateReadOnly
		locked   = repository.WorkspaceStateLocked
	)
	for name, tc := range map[string]struct {
		state   repository.WorkspaceState
		method  string
		allowed route.WorkspaceStates
		want    resterrors.ErrorType
	}{
		"active runs writes":                         {state: repository.WorkspaceStateActive, method: write},
		"read_only runs reads":                       {state: readOnly, method: read},
		"read_only refuses writes":                   {state: readOnly, method: write, want: resterrors.WorkspaceReadOnly},
		"read_only runs writes allowed there":        {state: readOnly, method: write, allowed: route.WorkspaceStates{ReadOnly: true}},
		"locked refuses reads":                       {state: locked, method: read, want: resterrors.WorkspaceLocked},
		"locked refuses writes allowed in read_only": {state: locked, method: write, allowed: route.WorkspaceStates{ReadOnly: true}, want: resterrors.WorkspaceLocked},
		"locked runs routes allowed there":           {state: locked, method: write, allowed: route.WorkspaceStates{ReadOnly: true, Locked: true}},
	} {
		t.Run(name, func(t *testing.T) {
			ws := wsMocks.NewWorkspace(t)
			ws.On("ID").Return(types.NewIDV7Random()).Maybe()
			ws.On("State").Return(tc.state).Once()

			var u workspace.ValidWorkspace
			ctx := route.WithWorkspaceStates(workspace.WithWorkspace(context.Background(), ws), tc.allowed)
			req := httptest.NewRequest(tc.method, "/", nil).WithContext(ctx)

			err := u.Check(req)

			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			requireRestError(t, err, tc.want)
		})
	}
}

// --- AuthenticatedWorkspaceUser ---

func TestAuthenticatedWorkspaceUser_Check_ValidMember(t *testing.T) {
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(true, nil)

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, userID))

	var u workspace.AuthenticatedWorkspaceUser
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	require.NoError(t, err)
	assert.Equal(t, ws.ID(), u.Workspace.ID())
	assert.Equal(t, userID, u.User.ID())
}

func TestAuthenticatedWorkspaceUser_Check_NotMember(t *testing.T) {
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(false, nil)

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, userID))

	var u workspace.AuthenticatedWorkspaceUser
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	requireRestError(t, err, resterrors.Forbidden)
}

func TestAuthenticatedWorkspaceUser_Check_MembershipError(t *testing.T) {
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(false, errors.New("cache error"))

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, userID))

	var u workspace.AuthenticatedWorkspaceUser
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	require.Error(t, err)
}

func TestAuthenticatedWorkspaceUser_Check_NoAuth(t *testing.T) {
	var u workspace.AuthenticatedWorkspaceUser
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	err := u.Check(req)

	// Auth is checked before workspace, so unauthenticated requests get Forbidden.
	requireRestError(t, err, resterrors.Forbidden)
}

func TestAuthenticatedWorkspaceUser_Check_InstanceAdminNotMember(t *testing.T) {
	// Instance admins get no way into a workspace they are not a member of.
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(false, nil)

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestAdminUser(t, userID))

	var u workspace.AuthenticatedWorkspaceUser
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	requireRestError(t, err, resterrors.Forbidden)
}

// --- AuthenticatedWorkspaceAdmin ---

func TestAuthenticatedWorkspaceAdmin_Check_Admin(t *testing.T) {
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(true, nil)
	ws.EXPECT().IsAdmin(mock.Anything, userID).Return(true, nil)

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, userID))

	var u workspace.AuthenticatedWorkspaceAdmin
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	require.NoError(t, err)
}

func TestAuthenticatedWorkspaceAdmin_Check_NotAdmin(t *testing.T) {
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(true, nil)
	ws.EXPECT().IsAdmin(mock.Anything, userID).Return(false, nil)

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, userID))

	var u workspace.AuthenticatedWorkspaceAdmin
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	requireRestError(t, err, resterrors.Forbidden)
}

func TestAuthenticatedWorkspaceAdmin_Check_AdminError(t *testing.T) {
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(true, nil)
	ws.EXPECT().IsAdmin(mock.Anything, userID).Return(false, errors.New("cache error"))

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestUser(t, userID))

	var u workspace.AuthenticatedWorkspaceAdmin
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	require.Error(t, err)
}

func TestAuthenticatedWorkspaceAdmin_Check_InstanceAdminNotMember(t *testing.T) {
	// Instance admins get no way into a workspace they are not a member of.
	userID := types.NewIDV7Random()
	ws := testhelpers.GetTestWorkspace(t)
	ws.EXPECT().IsMember(mock.Anything, userID).Return(false, nil)

	ctx := workspace.WithWorkspace(context.Background(), ws)
	ctx = authctx.WithSession(ctx, &repository.Session{
		ID:   types.NewIDV7Random(),
		User: userID,
	})
	ctx = authctx.WithUser(ctx, testhelpers.GetTestAdminUser(t, userID))

	var u workspace.AuthenticatedWorkspaceAdmin
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)

	err := u.Check(req)

	requireRestError(t, err, resterrors.Forbidden)
}

// requireRestError asserts that err is a *resterrors.Error with the given type.
func requireRestError(t *testing.T, err error, expected resterrors.ErrorType) {
	t.Helper()
	require.Error(t, err)
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, expected, restErr.Type)
}
