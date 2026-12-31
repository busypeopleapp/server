package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// integrationToken is an integration's access token: random, no dots.
const integrationToken = "aW50ZWdyYXRpb24tdG9rZW4tZm9yLXRoZS10ZXN0cw"

// testAccess is the access of an integration holding tasks:write.
func testAccess() integrations.Access {
	return integrations.Access{
		Integration: types.NewIDV7Random(),
		Workspace:   types.NewIDV7Random(),
		Bot:         types.NewIDV7Random(),
		Scopes:      []integrations.Scope{integrations.ScopeTasksWrite},
		ExpiresAt:   time.Now().Add(time.Hour),
	}
}

// botUser is the bot of an access.
func botUser(a integrations.Access) users.User {
	return users.UserFromDB(&repository.User{Active: true, ID: a.Bot, Kind: repository.UserKindBot}, nil, nil, nil, nil)
}

// integrationRequest is a request carrying the integration token.
func integrationRequest(path string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+integrationToken)
	return req
}

// recordedCall captures the call the middleware records.
func recordedCall(mk *mocks) *integrations.CallParams {
	got := &integrations.CallParams{}
	mk.integrations.EXPECT().RecordCall(mock.Anything).Run(func(p integrations.CallParams) { *got = p }).Once()
	return got
}

func TestMiddleware_Integration_RunsAsTheBot(t *testing.T) {
	m, mk := getInstance(t)
	a := testAccess()
	mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).Return(a, nil).Once()
	mk.integrations.EXPECT().CountCall(mock.Anything, a).
		Return(integrations.Rate{Allowed: true, Limit: 600, Remaining: 599}, nil).Once()
	mk.users.EXPECT().Get(mock.Anything, a.Bot).Return(botUser(a), nil).Once()
	got := recordedCall(mk)

	var gotUser users.User
	var gotAccess integrations.Access
	var gotSession *repository.Session
	handler := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = authctx.GetUser(r.Context())
		gotSession = authctx.GetSession(r.Context())
		gotAccess, _ = integrations.GetAccess(r.Context())
		w.WriteHeader(http.StatusCreated)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, integrationRequest("/"))

	assert.Equal(t, http.StatusCreated, rec.Code)
	require.NotNil(t, gotUser)
	assert.Equal(t, a.Bot, gotUser.ID())
	assert.Nil(t, gotSession, "an integration has no session")
	assert.Equal(t, a, gotAccess)
	assert.Equal(t, a.Integration, got.Access.Integration)
	assert.Equal(t, http.StatusCreated, got.Status)
	assert.Equal(t, integrations.OutcomeOK, got.Outcome)
	assert.Equal(t, "unmatched", got.Route)
	assert.False(t, got.NoHistory)
}

func TestMiddleware_Integration_RecordsTheRouteTemplate(t *testing.T) {
	m, mk := getInstance(t)
	a := testAccess()
	mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).Return(a, nil).Once()
	mk.integrations.EXPECT().CountCall(mock.Anything, a).Return(integrations.Rate{Allowed: true}, nil).Once()
	mk.users.EXPECT().Get(mock.Anything, a.Bot).Return(botUser(a), nil).Once()
	got := recordedCall(mk)

	project, task := types.NewIDV7Random(), types.NewIDV7Random()
	router := mux.NewRouter()
	router.Use(m.Middleware)
	router.HandleFunc("/projects/{id}/tasks/{task_id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	router.ServeHTTP(httptest.NewRecorder(), integrationRequest("/projects/"+project.String()+"/tasks/"+task.String()))

	assert.Equal(t, "/projects/{id}/tasks/{task_id}", got.Route, "the template, never the path")
	require.NotNil(t, got.Target)
	assert.Equal(t, integrations.Target{Type: "task", ID: task.String()}, *got.Target)
	assert.Equal(t, integrations.OutcomeClientError, got.Outcome)
}

func TestMiddleware_Integration_UncountedRoute(t *testing.T) {
	m, mk := getInstance(t)
	a := testAccess()
	m.SetRoutes([]route.Options{
		{Method: http.MethodGet, Path: "/forms/{id}", IntegrationsUncounted: true},
		{Method: http.MethodGet, Path: "/chats/{id}"},
	})
	mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).Return(a, nil).Twice()
	mk.integrations.EXPECT().RecordCall(mock.Anything).Return().Twice()
	mk.users.EXPECT().Get(mock.Anything, a.Bot).Return(botUser(a), nil).Once()
	router := mux.NewRouter()
	router.Use(m.Middleware)
	for _, path := range []string{"/forms/{id}", "/chats/{id}"} {
		router.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	}

	// Served although the integration has no call left this minute.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, integrationRequest("/forms/"+types.NewIDV7Random().String()))
	assert.Equal(t, http.StatusNoContent, rec.Code)

	mk.integrations.EXPECT().CountCall(mock.Anything, a).
		Return(integrations.Rate{FirstRefused: true, Reset: time.Now().Add(time.Minute)}, nil).Once()
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, integrationRequest("/chats/"+types.NewIDV7Random().String()))
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
}

func TestMiddleware_Integration_TargetOfAPlainID(t *testing.T) {
	m, mk := getInstance(t)
	a := testAccess()
	mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).Return(a, nil).Once()
	mk.integrations.EXPECT().CountCall(mock.Anything, a).Return(integrations.Rate{Allowed: true}, nil).Once()
	mk.users.EXPECT().Get(mock.Anything, a.Bot).Return(botUser(a), nil).Once()
	got := recordedCall(mk)

	chat := types.NewIDV7Random()
	router := mux.NewRouter()
	router.Use(m.Middleware)
	router.HandleFunc("/chats/{id}/messages", func(http.ResponseWriter, *http.Request) {})
	router.ServeHTTP(httptest.NewRecorder(), integrationRequest("/chats/"+chat.String()+"/messages"))

	require.NotNil(t, got.Target)
	assert.Equal(t, integrations.Target{Type: "chats", ID: chat.String()}, *got.Target)
}

func TestMiddleware_Integration_InvalidToken(t *testing.T) {
	m, mk := getInstance(t)
	mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).
		Return(integrations.Access{}, integrations.ErrInvalidToken).Once()
	refused := testhelpers.WatchMetric(t, "bp_integrations_calls_tokens_refused_total", "reason", "invalid")

	called := false
	handler := m.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, integrationRequest("/"))

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.BadAuthentication)
	refused(1)
}

func TestMiddleware_Integration_Off(t *testing.T) {
	m, mk := getInstance(t)
	mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).
		Return(integrations.Access{}, &integrations.UnavailableError{By: integrations.StoppedByWorkspace}).Once()

	called := false
	handler := m.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, integrationRequest("/"))

	assert.False(t, called)
	assertErrorType(t, rec, resterrors.IntegrationsOff)
	assertErrorDetails(t, rec, "workspace")
}

func TestMiddleware_Integration_RateLimited(t *testing.T) {
	for _, tt := range []struct {
		name      string
		first     bool
		noHistory bool
	}{
		{"the first refusal of a window is in the history", true, false},
		{"the next ones are counted only", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, mk := getInstance(t)
			a := testAccess()
			mk.integrations.EXPECT().Authenticate(mock.Anything, integrationToken).Return(a, nil).Once()
			mk.integrations.EXPECT().CountCall(mock.Anything, a).Return(integrations.Rate{
				Allowed: false, Limit: 10, Reset: time.Now().Add(20 * time.Second), FirstRefused: tt.first,
			}, nil).Once()
			got := recordedCall(mk)

			called := false
			handler := m.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, integrationRequest("/"))

			assert.False(t, called)
			assertErrorType(t, rec, resterrors.RateLimit)
			retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
			require.NoError(t, err)
			assert.InDelta(t, 20, retry, 1)
			assert.Equal(t, integrations.OutcomeRateLimited, got.Outcome)
			assert.Equal(t, tt.noHistory, got.NoHistory)
		})
	}
}

func TestMiddleware_SessionTokenNeverReachesIntegrations(t *testing.T) {
	m, mk := getInstance(t)
	sess := &repository.Session{ID: types.NewIDV7Random(), User: types.NewIDV7Random()}
	setupAuthenticated(t, mk, sess, users.UserFromDB(&repository.User{Active: true, ID: sess.User}, nil, nil, nil, nil))

	handler := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.False(t, auth.IsIntegration(r.Context()))
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, authenticatedRequest())
	assert.Equal(t, http.StatusOK, rec.Code)
	// The integrations mock has no expectation: any call fails the test.
}

// scopedRequest is a request of an integration holding tasks:write, on a
// route declaring scope.
func scopedRequest(t *testing.T, scope route.Scope) (*http.Request, integrations.Access) {
	t.Helper()
	a := testAccess()
	ctx := integrations.WithAccess(t.Context(), a)
	ctx = authctx.WithUser(ctx, botUser(a))
	ctx = route.WithScopeContext(ctx, scope)
	return httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil), a
}

func TestCheckIntegration(t *testing.T) {
	t.Run("a person is never checked", func(t *testing.T) {
		req := httptest.NewRequestWithContext(route.WithScopeContext(t.Context(), ""), http.MethodGet, "/", nil)
		require.NoError(t, auth.CheckIntegration(req))
	})

	for _, tt := range []struct {
		name    string
		scope   route.Scope
		details []string
	}{
		{"a route without a scope refuses integrations", "", nil},
		{"a scope the token does not hold is refused, named", "chats:read", []string{"chats:read"}},
		{"the scope held passes", "tasks:write", nil},
		{"a write scope includes its read scope", "tasks:read", nil},
		{"any integration passes", route.ScopeAnyIntegration, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := scopedRequest(t, tt.scope)
			err := auth.CheckIntegration(req)
			if tt.scope == "" || tt.details != nil {
				restErr, ok := errors.AsType[*resterrors.Error](err)
				require.True(t, ok, "%v", err)
				assert.Equal(t, resterrors.IntegrationScope, restErr.Type)
				assert.Equal(t, tt.details, restErr.Details)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestInputs_Integration(t *testing.T) {
	t.Run("an authenticated user input runs as the bot, its id as the session's user", func(t *testing.T) {
		req, a := scopedRequest(t, "tasks:read")
		var in auth.AuthenticatedUser
		require.NoError(t, in.Check(req))
		assert.Equal(t, a.Bot, in.User.ID())
		assert.Equal(t, a.Bot, in.Session.User)
		assert.True(t, in.Session.ID.Zero())
	})

	t.Run("a maybe authenticated input refuses a route without a scope", func(t *testing.T) {
		req, _ := scopedRequest(t, "")
		var in auth.MaybeAuthenticatedUser
		assertIntegrationScope(t, in.Check(req))
	})

	t.Run("an instance admin input always refuses", func(t *testing.T) {
		req, _ := scopedRequest(t, route.ScopeAnyIntegration)
		var in auth.AuthenticatedInstanceAdmin
		assertIntegrationScope(t, in.Check(req))
	})

	t.Run("a handler requires a scope", func(t *testing.T) {
		req, _ := scopedRequest(t, route.ScopeAnyIntegration)
		require.NoError(t, auth.RequireScope(req.Context(), "tasks:read"))
		assertIntegrationScope(t, auth.RequireScope(req.Context(), "files:read"))
		require.NoError(t, auth.RequireScope(context.Background(), "files:read"), "a person is never checked")
	})
}

// assertIntegrationScope asserts an IntegrationScope error.
func assertIntegrationScope(t *testing.T, err error) {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, resterrors.IntegrationScope, restErr.Type)
}
