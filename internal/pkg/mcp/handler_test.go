package mcp_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/testhelpers"
)

const metadataURL = "https://api.example/.well-known/oauth-protected-resource/mcp/test-slug"

func Test_ServeHTTP_Preflight(t *testing.T) {
	h, _ := getHandler(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodOptions, mcp.Path+"/"+slug, nil))
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, w.Header().Get("Access-Control-Allow-Headers"), "Authorization")
}

func Test_ServeHTTP_NoSlug(t *testing.T) {
	h, _ := getHandler(t)
	for _, target := range []string{mcp.Path, mcp.Path + "/", mcp.Path + "/a/b"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, target, nil))
		assert.Equal(t, http.StatusNotFound, w.Code, target)
	}
}

func Test_ServeHTTP_NoToken(t *testing.T) {
	h, m := getHandler(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, mcp.Path+"/"+slug, nil))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, `Bearer resource_metadata="`+metadataURL+`"`, w.Header().Get("WWW-Authenticate"))
}

func Test_ServeHTTP_InvalidToken(t *testing.T) {
	h, m := getHandler(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{}, oauth.ErrInvalidToken).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, `Bearer resource_metadata="`+metadataURL+`", error="invalid_token"`,
		w.Header().Get("WWW-Authenticate"))
}

func Test_ServeHTTP_OtherWorkspace(t *testing.T) {
	h, m := getHandler(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{
		Grant: oauth.Grant{ID: grantID, User: userID, Workspace: grantID},
	}, nil).Once()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(testhelpers.GetTestWorkspace(t), nil).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Header().Get("WWW-Authenticate"), `error="invalid_token"`)
}

func Test_ServeHTTP_UnknownWorkspace(t *testing.T) {
	h, m := getHandler(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{}, nil).Once()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(nil, workspaces.ErrNoSuchWorkspace).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func Test_ServeHTTP_Unavailable(t *testing.T) {
	h, m := getHandler(t)
	ws := testhelpers.GetTestWorkspace(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{
		Grant: oauth.Grant{ID: grantID, User: userID, Workspace: ws.ID()},
	}, nil).Once()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(ws, nil).Once()
	m.oauth.On("RequireAvailable", mock.Anything, mcp.Resource, ws.ID()).Return(oauth.ErrUnavailable).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "not available in this workspace")
}

func Test_ServeHTTP_NotMember(t *testing.T) {
	h, m := getHandler(t)
	ws := testhelpers.GetTestWorkspace(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{
		Grant: oauth.Grant{ID: grantID, User: userID, Workspace: ws.ID()},
	}, nil).Once()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(ws, nil).Once()
	m.oauth.On("RequireAvailable", mock.Anything, mcp.Resource, ws.ID()).Return(nil).Once()
	m.users.On("Get", mock.Anything, userID).Return(testUser(t), nil).Once()
	m.workspaces.On("IsMember", mock.Anything, ws.ID(), userID).Return(false, nil).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func Test_ServeHTTP_Locked(t *testing.T) {
	h, m := getHandler(t)
	ws := workspaceIn(t, repository.WorkspaceStateLocked)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{
		Grant: oauth.Grant{ID: grantID, User: userID, Workspace: ws.ID()},
	}, nil).Once()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(ws, nil).Once()
	m.oauth.On("RequireAvailable", mock.Anything, mcp.Resource, ws.ID()).Return(nil).Once()
	m.users.On("Get", mock.Anything, userID).Return(testUser(t), nil).Once()
	m.workspaces.On("IsMember", mock.Anything, ws.ID(), userID).Return(true, nil).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "locked")
}

func Test_ServeHTTP_Failure(t *testing.T) {
	h, m := getHandler(t)
	m.metadata.On("ResourceMetadataURL", mock.Anything, slug).Return(metadataURL).Once()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{}, errors.New("boom")).Once()
	w := post(h, "tools/list", map[string]any{})
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "boom")
}

func Test_ToolsList(t *testing.T) {
	tests := []struct {
		name   string
		scopes []oauth.Scope
		has    []string
		hasNot []string
	}{
		{
			name:   "read only",
			scopes: []oauth.Scope{mcp.ScopeRead},
			has: []string{
				"whoami", "list_tasks", "search_tasks", "get_document", "list_events", "read_messages", "get_milestone",
			},
			hasNot: []string{
				"create_task", "update_task", "create_document", "post_message", "answer_invitation",
				"create_milestone", "update_milestone", "close_sprint", "create_label", "update_label",
				"delete_label", "delete_milestone", "update_sprint_settings", "update_project", "update_document",
				"move_document", "delete_document",
			},
		},
		{
			name:   "read and write",
			scopes: []oauth.Scope{mcp.ScopeRead, mcp.ScopeWrite},
			has: []string{
				"whoami", "create_task", "post_message", "mark_notifications_read", "create_milestone",
				"update_milestone", "close_sprint", "create_label", "update_label", "delete_label",
				"delete_milestone", "update_sprint_settings", "update_project", "update_document", "move_document",
				"delete_document",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, tt.scopes...)
			w := post(h, "tools/list", map[string]any{})
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var resp rpc
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
			var list struct {
				Tools []struct {
					Name        string `json:"name"`
					Annotations struct {
						ReadOnlyHint bool `json:"readOnlyHint"`
					} `json:"annotations"`
				} `json:"tools"`
			}
			require.NoError(t, json.Unmarshal(resp.Result, &list))
			names := map[string]bool{}
			for _, tool := range list.Tools {
				names[tool.Name] = tool.Annotations.ReadOnlyHint
			}
			for _, n := range tt.has {
				assert.Contains(t, names, n)
			}
			for _, n := range tt.hasNot {
				assert.NotContains(t, names, n)
			}
			// Projects and project groups are created through the REST
			// API only, never by an MCP tool.
			for n := range names {
				assert.NotRegexp(t, `^(create|add|new)_project`, n)
			}
			assert.True(t, names["whoami"])
		})
	}
}

func Test_Whoami(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, true, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(true)
	var out mcp.WhoamiOutput
	res := call(t, h, "whoami", map[string]any{}, &out)
	require.False(t, res.IsError, toolText(res))
	assert.Equal(t, mcp.UserRef{ID: userID.String(), Name: "Ada Lovelace", Email: "ada@example.com"}, out.User)
	assert.Equal(t, slug, out.Workspace.Slug)
	assert.True(t, out.Admin)
	assert.False(t, out.CanWrite)
	assert.Equal(t, "fr_FR", out.Locale)
	assert.Equal(t, "Europe/Paris", out.TimeZone)
	require.Len(t, m.calls, 1)
	assert.Equal(t, "whoami", m.calls[0].Tool)
	assert.Equal(t, oauth.OutcomeOK, m.calls[0].Outcome)
	assert.Equal(t, grantID, m.calls[0].Access.Grant.ID)
}

func Test_RateLimited(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.settings.On("GetUint16", mock.Anything, mcp.SettingsCategory, mcp.SettingsCallsPerMinute).
		Return(uint16(60), nil).Once()
	m.cache.On("Incr", mock.Anything, mock.Anything, mock.Anything).Return(int64(61)).Once()
	m.oauth.On("RecordCall", mock.Anything, mock.MatchedBy(func(p oauth.CallParams) bool {
		return p.Outcome == oauth.OutcomeRateLimited && p.Tool == "whoami"
	})).Once()
	res := call(t, h, "whoami", map[string]any{}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "at most 60 a minute")
}

func Test_UnexpectedErrorHidden(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.notifications.On("List", mock.Anything, mock.Anything).Return(nil, int64(0), errors.New("secret detail")).Once()
	res := call(t, h, "list_notifications", map[string]any{}, nil)
	assert.True(t, res.IsError)
	assert.NotContains(t, toolText(res), "secret detail")
	assert.True(t, strings.HasPrefix(toolText(res), "internal error"), toolText(res))
	require.Len(t, m.calls, 1)
	assert.Equal(t, oauth.OutcomeError, m.calls[0].Outcome)
}

func Test_SearchMembers(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	m.workspaces.On("SearchMembers", mock.Anything, mock.MatchedBy(func(p workspaces.SearchMembersParams) bool {
		return p.Text != nil && *p.Text == "grace" && p.Limit == mcp.DefaultLimit
	})).Return([]workspaces.WorkspaceMember{
		{UserID: userID, Email: "grace@example.com", Active: true, FirstName: "Grace", LastName: "Hopper"},
		{UserID: grantID, Email: "gone@example.com", Active: true, Removed: true},
	}, int64(2), nil).Once()
	var out mcp.SearchMembersOutput
	res := call(t, h, "search_members", map[string]any{"query": "grace"}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Members, 1)
	assert.Equal(t, "Grace Hopper", out.Members[0].Name)
}

func Test_SearchMembers_ShortQuery(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	res := call(t, h, "search_members", map[string]any{"query": "ab"}, nil)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), "3 characters")
}
