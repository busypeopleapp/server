package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	i18nMocks "busypeople.tech/server/testhelpers/mocks/internals/i18n"
	mcpMocks "busypeople.tech/server/testhelpers/mocks/internals/mcp"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

const (
	slug  = "test-slug"
	token = "the-token"
)

var (
	userID   = types.NewIDV7Random()
	grantID  = types.NewIDV7Random()
	clientID = types.NewIDV7Random()
)

type mocks struct {
	oauth             *mcpMocks.OAuth
	metadata          *mcpMocks.Metadata
	settings          *mcpMocks.Settings
	workspaceSettings *mcpMocks.WorkspaceSettings
	users             *mcpMocks.Users
	workspaces        *mcpMocks.Workspaces
	projects          *mcpMocks.Projects
	labels            *mcpMocks.Labels
	documents         *mcpMocks.Documents
	calendars         *mcpMocks.Calendars
	chats             *mcpMocks.Chats
	notifications     *mcpMocks.Notifications
	emoji             *mcpMocks.Emoji
	guests            *mcpMocks.Guests
	files             *mcpMocks.Files
	cache             *cachestoreMocks.Storer
	db                pgxmock.PgxConnIface
	// calls are the tool calls recorded.
	calls []oauth.CallParams
}

func getHandler(t testing.TB) (*mcp.Handler, *mocks) {
	t.Helper()
	m := &mocks{
		oauth:             mcpMocks.NewOAuth(t),
		metadata:          mcpMocks.NewMetadata(t),
		settings:          mcpMocks.NewSettings(t),
		workspaceSettings: mcpMocks.NewWorkspaceSettings(t),
		users:             mcpMocks.NewUsers(t),
		workspaces:        mcpMocks.NewWorkspaces(t),
		projects:          mcpMocks.NewProjects(t),
		labels:            mcpMocks.NewLabels(t),
		documents:         mcpMocks.NewDocuments(t),
		calendars:         mcpMocks.NewCalendars(t),
		chats:             mcpMocks.NewChats(t),
		notifications:     mcpMocks.NewNotifications(t),
		emoji:             mcpMocks.NewEmoji(t),
		guests:            mcpMocks.NewGuests(t),
		files:             mcpMocks.NewFiles(t),
		cache:             cachestoreMocks.NewStorer(t),
	}
	database, _, write := testhelpers.GetTestDB(t)
	m.db = write
	h := mcp.New(
		m.oauth,
		m.metadata,
		testhelpers.GetTestApps(t),
		m.settings,
		m.workspaceSettings,
		m.users,
		m.workspaces,
		m.projects,
		m.labels,
		m.documents,
		m.calendars,
		m.chats,
		m.notifications,
		m.emoji,
		m.guests,
		m.files,
		database,
		m.cache,
		zap.NewNop(),
		rest.Config{PublicURL: "https://api.example/"},
	)
	// A task's family is the task as given, unless a test says otherwise.
	m.projects.On("TaskFamily", mock.Anything, mock.Anything).Return(
		func(_ context.Context, t projects.Task, _ ...pgx.Tx) (projects.Task, *projects.TaskParent, error) {
			return t, nil, nil
		}).Maybe()
	return h, m
}

// expectCaller authenticates the token as the test user's grant in the
// test workspace, with scopes, a member (admin or not).
func (m *mocks) expectCaller(t testing.TB, admin bool, scopes ...oauth.Scope) {
	t.Helper()
	m.expectCallerIn(t, testhelpers.GetTestWorkspace(t), admin, scopes...)
}

// expectCallerIn authenticates the token as the test user's grant in a
// workspace, with scopes, a member (admin or not).
func (m *mocks) expectCallerIn(t testing.TB, ws workspaces.Workspace, admin bool, scopes ...oauth.Scope) {
	t.Helper()
	m.oauth.On("Authenticate", mock.Anything, mcp.Resource, token).Return(oauth.Access{
		Grant: oauth.Grant{
			ID: grantID, Client: clientID, User: userID, Workspace: ws.ID(), Resource: mcp.Resource, Scopes: scopes,
		},
		Scopes: scopes,
	}, nil).Once()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(ws, nil).Once()
	m.oauth.On("RequireAvailable", mock.Anything, mcp.Resource, ws.ID()).Return(nil).Once()
	m.users.On("Get", mock.Anything, userID).Return(testUser(t), nil).Maybe()
	m.workspaces.On("IsMember", mock.Anything, ws.ID(), userID).Return(true, nil).Once()
	m.workspaces.On("IsAdmin", mock.Anything, ws.ID(), userID).Return(admin, nil).Once()
	m.oauth.On("ClientByID", mock.Anything, clientID).
		Return(oauth.Client{ID: clientID, Name: "Claude", LogoHash: "0123456789abcdef0123"}, nil).Maybe()
}

// workspaceIn returns the test workspace in a state.
func workspaceIn(t testing.TB, state repository.WorkspaceState) *workspacesMocks.Workspace {
	t.Helper()
	id := testhelpers.GetTestWorkspace(t).ID()
	ws := workspacesMocks.NewWorkspace(t)
	ws.On("ID").Return(id).Maybe()
	ws.On("State").Return(state).Maybe()
	return ws
}

// expectToolCall lets one tool call through the rate limit and records it.
func (m *mocks) expectToolCall() {
	m.settings.On("GetUint16", mock.Anything, mcp.SettingsCategory, mcp.SettingsCallsPerMinute).
		Return(uint16(60), nil).Once()
	m.cache.On("Incr", mock.Anything, mock.MatchedBy(func(k string) bool {
		return strings.HasPrefix(k, "mcp:calls:"+grantID.String()+":")
	}), mock.Anything).Return(int64(1)).Once()
	m.oauth.On("RecordCall", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		m.calls = append(m.calls, args.Get(1).(oauth.CallParams))
	}).Once()
}

// expectNicknames answers whether the workspace uses nicknames.
func (m *mocks) expectNicknames(used bool) {
	m.workspaceSettings.On("Bool", mock.Anything, mock.Anything, mock.Anything).Return(used, nil).Maybe()
}

// testUser is the test user: active, French, in Paris, named Ada Lovelace.
func testUser(t testing.TB) users.User {
	t.Helper()
	loc := i18nMocks.NewLocale(t)
	loc.On("Code").Return(repository.Locale("fr_FR")).Maybe()
	u := usersMocks.NewUser(t)
	u.On("ID").Return(userID).Maybe()
	u.On("Email").Return("ada@example.com").Maybe()
	u.On("Active").Return(true).Maybe()
	u.On("Locale").Return(loc).Maybe()
	u.On("TimeZone").Return(new("Europe/Paris")).Maybe()
	u.On("GetNames", mock.Anything, mock.Anything).
		Return(users.Names{FirstName: new("Ada"), LastName: new("Lovelace")}, nil).Maybe()
	return u
}

// rpc is a JSON-RPC answer.
type rpc struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// toolResult is the result of a tool call.
type toolResult struct {
	IsError           bool            `json:"isError"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	Content           []struct {
		Text string `json:"text"`
	} `json:"content"`
}

// post sends a JSON-RPC request with the token.
func post(h http.Handler, method string, params any) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	r := httptest.NewRequest(http.MethodPost, mcp.Path+"/"+slug, strings.NewReader(string(body)))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Mcp-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// call calls a tool and decodes its structured result into out (when not
// nil); returns the result.
func call(t testing.TB, h http.Handler, tool string, args, out any) toolResult {
	t.Helper()
	w := post(h, "tools/call", map[string]any{"name": tool, "arguments": args})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp rpc
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), w.Body.String())
	require.Nil(t, resp.Error, w.Body.String())
	var res toolResult
	require.NoError(t, json.Unmarshal(resp.Result, &res))
	if out != nil && !res.IsError {
		require.NoError(t, json.Unmarshal(res.StructuredContent, out), string(resp.Result))
	}
	return res
}

// toolText is the text of a tool result: the error message of a failed call.
func toolText(res toolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	return res.Content[0].Text
}
