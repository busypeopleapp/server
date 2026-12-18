package oauthserver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/oauthserver"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	serverMocks "busypeople.tech/server/testhelpers/mocks/internals/oauthserver"
)

const (
	publicURL = "https://api.example"
	slug      = "test-slug"
	notes     = "notes"
)

type mocks struct {
	oauth        *serverMocks.OAuth
	integrations *serverMocks.Integrations
	workspaces   *serverMocks.Workspaces
	cache        *cachestoreMocks.Storer
}

func getHandler(t testing.TB) (*oauthserver.Handler, *mocks) {
	t.Helper()
	m := &mocks{
		oauth:        serverMocks.NewOAuth(t),
		integrations: serverMocks.NewIntegrations(t),
		workspaces:   serverMocks.NewWorkspaces(t),
		cache:        cachestoreMocks.NewStorer(t),
	}
	h := oauthserver.New(
		m.oauth,
		m.integrations,
		m.workspaces,
		m.cache,
		rest.Config{PublicURL: publicURL + "/"},
		zap.NewNop(),
	)
	return h, m
}

// expectWorkspace answers the test workspace by its slug.
func (m *mocks) expectWorkspace(t testing.TB) {
	t.Helper()
	m.workspaces.On("GetBySlug", mock.Anything, slug).Return(testhelpers.GetTestWorkspace(t), nil).Once()
}

// expectRegistrations answers how many clients the caller's address
// registered this hour, this one included.
func (m *mocks) expectRegistrations(n int64) {
	m.cache.On("Incr", mock.Anything, mock.MatchedBy(func(k string) bool { return strings.HasPrefix(k, "oauth:register:") }),
		time.Hour).
		Return(n).
		Once()
}

// expectNoWorkspace answers that no workspace has a slug.
func (m *mocks) expectNoWorkspace(s string) {
	m.workspaces.On("GetBySlug", mock.Anything, s).Return(nil, workspaces.ErrNoSuchWorkspace).Once()
}

// serve runs a request through the handler, with a form body when given.
func serve(h http.Handler, method, target string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return serveRequest(h, r)
}

// serveRequest runs a request through the handler.
func serveRequest(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// decode reads a JSON body.
func decode(t testing.TB, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func init() {
	if err := oauth.RegisterResource(oauth.ResourceSpec{
		Name: notes, Path: "/notes", Scopes: []oauth.Scope{"notes:read", "notes:write"},
	}); err != nil {
		panic(err)
	}
}
