package oauth_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/oauth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resources_HandleGetRequest(t *testing.T) {
	ws := testhelpers.GetTestWorkspace(t)
	request := module.Request{
		ID: "req1", Workspace: ws.ID(), RedirectURI: "cursor://anysphere.cursor-retrieval/oauth/callback",
		Resource: "mcp", Scopes: []module.Scope{"mcp:read", "mcp:write"},
	}
	client := module.Client{
		ID: types.NewIDV7Random(), Name: "Cursor", LogoURI: "https://cursor.example/logo.png",
		LogoHash: "0123456789abcdef0123456789abcdef",
	}
	input := func() oauth.RequestInput {
		caller := callerIn(ws.ID(), types.NewIDV7Random())
		caller.Workspace = ws
		return oauth.RequestInput{AuthenticatedWorkspaceUser: caller, ID: "req1"}
	}

	t.Run("the request, for the consent page", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Request", mock.Anything, "req1").Return(request, client, nil).Once()
		m.On("Availability", mock.Anything, "mcp", ws.ID()).
			Return(module.Availability{Reason: module.ReasonDisabled}, nil).Once()
		resp, err := r.HandleGetRequest(t.Context(), input())
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(oauth.RequestOutput)
		require.True(t, ok)
		assert.Equal(t, "cursor", out.RedirectHost)
		assert.Equal(t, "mcp", out.Resource)
		assert.Equal(t, []string{"mcp:read", "mcp:write"}, out.Scopes)
		assert.Equal(t, "Cursor", out.Client.Name)
		assert.Nil(t, out.Client.URI)
		assert.Equal(t, new(publicURL+"/oauth/clients/"+client.ID.String()+"/logo?v=0123456789abcdef"),
			out.Client.LogoURI, "the copy on the API, never the registered URL")
		assert.Equal(t, "test-slug", out.Workspace.Slug)
		assert.False(t, out.Available)
		assert.Equal(t, new(module.ReasonDisabled), out.UnavailableReason)
	})

	t.Run("a request of another workspace", func(t *testing.T) {
		r, m := getInstance(t)
		other := request
		other.Workspace = types.NewIDV7Random()
		m.On("Request", mock.Anything, "req1").Return(other, client, nil).Once()
		_, err := r.HandleGetRequest(t.Context(), input())
		assertRESTError(t, err, resterrors.Forbidden)
	})

	t.Run("an expired request", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Request", mock.Anything, "req1").Return(module.Request{}, module.Client{}, module.ErrNoSuchRequest).Once()
		_, err := r.HandleGetRequest(t.Context(), input())
		assertRESTError(t, err, resterrors.NotFound)
	})
}

func Test_Resources_HandleAnswerRequest(t *testing.T) {
	ws, user := types.NewIDV7Random(), types.NewIDV7Random()
	input := func(approve bool, scopes ...string) oauth.AnswerInput {
		return oauth.AnswerInput{
			AuthenticatedWorkspaceUser: callerIn(ws, user), ID: "req1", Approve: approve, Scopes: scopes,
		}
	}

	t.Run("approves with the chosen scopes", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Answer", mock.Anything, module.AnswerParams{
			ID: "req1", Workspace: ws, User: user, Approve: true, Scopes: []module.Scope{"mcp:read"},
		}).Return("https://app.example/cb?code=c", nil).Once()
		resp, err := r.HandleAnswerRequest(t.Context(), input(true, "mcp:read"))
		require.NoError(t, err)
		assert.Equal(t, oauth.AnswerOutput{RedirectURL: "https://app.example/cb?code=c"}, resp.Response)
	})

	t.Run("a denial ignores the scopes", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Answer", mock.Anything, module.AnswerParams{ID: "req1", Workspace: ws, User: user}).
			Return("https://app.example/cb?error=access_denied", nil).Once()
		_, err := r.HandleAnswerRequest(t.Context(), input(false, "mcp:read"))
		require.NoError(t, err)
	})

	for name, tc := range map[string]struct {
		err  error
		want resterrors.ErrorType
	}{
		"already answered":     {module.ErrRequestAnswered, resterrors.Conflict},
		"unavailable":          {module.ErrUnavailable, resterrors.Forbidden},
		"without reading":      {module.ErrInvalidScope, resterrors.InvalidRequest},
		"of another workspace": {module.ErrOtherWorkspace, resterrors.Forbidden},
	} {
		t.Run(name, func(t *testing.T) {
			r, m := getInstance(t)
			m.On("Answer", mock.Anything, mock.Anything).Return("", tc.err).Once()
			_, err := r.HandleAnswerRequest(t.Context(), input(true, "mcp:write"))
			assertRESTError(t, err, tc.want)
		})
	}
}

func Test_Resources_Grants(t *testing.T) {
	ws, user, grant := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("lists the caller's grants", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("Grants", mock.Anything, ws, user).Return([]module.GrantInfo{{
			//nolint:modernize // a struct field's type cannot be elided
			Grant: module.Grant{
				ID: grant, Resource: "mcp", Scopes: []module.Scope{"mcp:read"}, CreatedAt: time.Now(),
			},
			ClientInfo: module.Client{Name: "Claude", URI: "https://claude.ai"},
			Calls30d:   7,
		}}, nil).Once()
		resp, err := r.HandleGetGrants(t.Context(), oauth.GrantsInput{AuthenticatedWorkspaceUser: callerIn(ws, user)})
		require.NoError(t, err)
		out, ok := resp.Response.(oauth.GrantsListOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, grant, out.List[0].ID)
		assert.Equal(t, "mcp", out.List[0].Resource)
		assert.Equal(t, new("https://claude.ai"), out.List[0].Client.URI)
		assert.Nil(t, out.List[0].Client.LogoURI, "no usable logo")
		assert.Equal(t, int64(7), out.List[0].Calls30d)
		assert.Nil(t, out.List[0].LastUsedAt)
	})

	t.Run("revokes a grant", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("RevokeGrant", mock.Anything, ws, user, grant).Return(nil).Once()
		in := oauth.GrantInput{AuthenticatedWorkspaceUser: callerIn(ws, user), ID: grant}
		_, err := r.HandleDeleteGrant(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("a grant the caller does not have", func(t *testing.T) {
		r, m := getInstance(t)
		m.On("RevokeGrant", mock.Anything, ws, user, grant).Return(module.ErrNoSuchGrant).Once()
		in := oauth.GrantInput{AuthenticatedWorkspaceUser: callerIn(ws, user), ID: grant}
		_, err := r.HandleDeleteGrant(t.Context(), in)
		assertRESTError(t, err, resterrors.NotFound)
	})

	t.Run("pages the calls of a grant", func(t *testing.T) {
		r, m := getInstance(t)
		in := oauth.CallsInput{
			AuthenticatedWorkspaceUser: callerIn(ws, user),
			PaginationInput:            testhelpers.GetTestPaginationInput(t, 0, 2),
			ID:                         grant,
		}
		m.On("Calls", mock.Anything, ws, user, grant, in.Limit(), in.Offset()).Return([]module.Call{
			{ID: types.NewIDV7Random(), Tool: "list_tasks", Outcome: module.OutcomeOK, Duration: 30 * time.Millisecond},
			{
				ID:           types.NewIDV7Random(),
				Tool:         "update_task",
				Outcome:      module.OutcomeError,
				ErrorMessage: "no such task",
				Target:       &module.Target{Type: "task", ID: "t1", Label: "Fix the login"},
			},
		}, int64(5), nil).Once()
		resp, err := r.HandleGetCalls(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(oauth.CallsListOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)
		assert.Equal(t, int64(30), out.List[0].DurationMS)
		assert.Nil(t, out.List[0].ErrorMessage)
		assert.Equal(t, new("no such task"), out.List[1].ErrorMessage)
		assert.Equal(t, &oauth.CallTargetOutput{Type: "task", ID: "t1", Label: "Fix the login"}, out.List[1].Target)
	})
}

// callerIn is a user authenticated on a workspace, as the middlewares
// leave it.
func callerIn(ws, user types.IDV7) workspace.AuthenticatedWorkspaceUser {
	var in workspace.AuthenticatedWorkspaceUser
	in.WorkspaceID = ws
	in.Session.User = user
	return in
}

// assertRESTError checks an error is a REST error of a type.
func assertRESTError(t *testing.T, err error, want resterrors.ErrorType) {
	t.Helper()
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, want, restErr.Type)
}
