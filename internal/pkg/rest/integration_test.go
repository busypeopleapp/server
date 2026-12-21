package rest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	yaml "github.com/pb33f/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

func Test_Server_IntegrationScopes(t *testing.T) {
	access := integrations.Access{
		Integration: types.NewIDV7Random(),
		Workspace:   types.NewIDV7Random(),
		Bot:         types.NewIDV7Random(),
		Scopes:      []integrations.Scope{integrations.ScopeTasksRead},
	}
	s := rest.New(nil, nil, nil, nil, nil, nil, nil, nil, rest.Config{}, zap.NewNop())
	handler := func(_ context.Context, _ specsAnonInput) (route.Response, error) {
		return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{Name: "ok"}}, nil
	}
	decoder := func(*http.Request, bool) (any, error) { return specsAnonInput{}, nil }
	rest.AddRoute(s, "items", http.MethodGet, "/closed", handler)
	rest.AddRoute(s, "items", http.MethodGet, "/read", handler, route.WithScope("tasks:read"))
	rest.AddRoute(s, "items", http.MethodGet, "/write", handler, route.WithScope("tasks:write"))
	rest.AddRoute(s, "items", http.MethodGet, "/any", handler, route.WithAnyIntegration())
	for _, p := range []string{"/items/closed", "/items/read", "/items/write", "/items/any"} {
		s.RegisterInputParser(p, http.MethodGet, decoder)
	}
	s.AddRawRoute("items", http.MethodGet, "/raw", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})

	serve := func(t *testing.T, path string, asIntegration bool) *httptest.ResponseRecorder {
		t.Helper()
		ctx := t.Context()
		if asIntegration {
			ctx = integrations.WithAccess(ctx, access)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil))
		return rec
	}
	assertRefused := func(t *testing.T, rec *httptest.ResponseRecorder, details ...string) {
		t.Helper()
		require.Equal(t, http.StatusForbidden, rec.Code)
		var body resterrors.Error
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, resterrors.IntegrationScope, body.Type)
		if len(details) > 0 {
			assert.Equal(t, details, body.Details)
		} else {
			assert.Empty(t, body.Details)
		}
	}

	t.Run("a route without scope refuses integrations", func(t *testing.T) {
		assertRefused(t, serve(t, "/items/closed", true))
		assert.Equal(t, http.StatusOK, serve(t, "/items/closed", false).Code)
	})
	t.Run("a route whose scope the token holds", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, serve(t, "/items/read", true).Code)
	})
	t.Run("a route whose scope the token lacks", func(t *testing.T) {
		assertRefused(t, serve(t, "/items/write", true), "tasks:write")
	})
	t.Run("a route open to any integration", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, serve(t, "/items/any", true).Code)
	})
	t.Run("a raw route refuses integrations", func(t *testing.T) {
		assertRefused(t, serve(t, "/items/raw", true))
		assert.Equal(t, http.StatusTeapot, serve(t, "/items/raw", false).Code)
	})
	t.Run("an unknown scope panics", func(t *testing.T) {
		assert.Panics(t, func() {
			rest.AddRoute(s, "items", http.MethodGet, "/unknown", handler, route.WithScope("nothing:read"))
		})
	})
}

func Test_Server_OpenAPISpecs_IntegrationScopes(t *testing.T) {
	spec := renderSpecsOf(t, rest.Config{}, "", func(s *rest.Server) {
		rest.AddRoute(
			s,
			"items",
			http.MethodGet,
			"/{id}",
			func(_ context.Context, _ specsAuthInput) (route.Response, error) {
				return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
			},
			route.WithResponse(http.StatusOK, &specsOutput{}, "Item"),
			route.WithScope("tasks:read"),
		)
		rest.AddRoute(
			s,
			"items",
			http.MethodGet,
			"",
			func(_ context.Context, _ specsAuthInput) (route.Response, error) {
				return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
			},
			route.WithResponse(http.StatusOK, &specsOutput{}, "Items"),
			route.WithAnyIntegration(),
		)
		rest.AddRoute(
			s,
			"items",
			http.MethodPost,
			"",
			func(_ context.Context, _ specsBodyInput) (route.Response, error) {
				return route.Response{StatusCode: http.StatusOK, Response: &specsOutput{}}, nil
			},
			route.WithDecodeBody(),
			route.WithResponse(http.StatusCreated, &specsOutput{}, "Created"),
		)
	})
	var raw map[string]any
	require.NoError(t, yaml.Unmarshal(spec, &raw))

	scheme := specsDig(t, raw, "components", "securitySchemes", "integrationToken")
	assert.Equal(t, "http", specsDig(t, scheme, "type"))
	assert.Equal(t, "bearer", specsDig(t, scheme, "scheme"))

	one := specsDig(t, raw, "paths", "/items/{id}", "get")
	assert.Equal(t, "tasks:read", specsDig(t, one, "x-integration-scope"))
	desc, _ := specsDig(t, one, "description").(string)
	assert.Contains(t, desc, "Integrations: open to the integration tokens holding the tasks:read scope")

	list := specsDig(t, raw, "paths", "/items", "get")
	assert.Equal(t, "*", specsDig(t, list, "x-integration-scope"))
	desc, _ = specsDig(t, list, "description").(string)
	assert.Contains(t, desc, "Integrations: open to every integration token")

	post, ok := specsDig(t, raw, "paths", "/items", "post").(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, post, "x-integration-scope")
	desc, _ = post["description"].(string)
	assert.NotContains(t, desc, "Integrations:")
}
