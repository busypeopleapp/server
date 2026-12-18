package cors_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"busypeople.tech/server/internal/pkg/rest/middlewares/cors"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/config"
)

// getConfig parses the CORS configuration from the environment, mirroring what
// the module's fx provider does.
func getConfig(t *testing.T) cors.Config {
	t.Helper()
	cfg, err := config.Parse[cors.Config]("CORS")
	require.NoError(t, err)
	return cfg
}

func newMiddleware(t *testing.T, origins string) *cors.Middleware {
	t.Helper()
	t.Setenv("CORS_ORIGINS", origins)
	t.Setenv("CORS_MAX_AGE", "300")
	return cors.New(getConfig(t), zap.NewNop())
}

func newDebugMiddleware(t *testing.T, origins string) (*cors.Middleware, *observer.ObservedLogs) {
	t.Helper()
	t.Setenv("CORS_ORIGINS", origins)
	t.Setenv("CORS_MAX_AGE", "300")
	t.Setenv("CORS_DEBUG", "true")
	core, logs := observer.New(zapcore.DebugLevel)
	m := cors.New(getConfig(t), zap.New(core))
	return m, logs
}

var testRoutes = []route.Options{
	{
		Method: http.MethodGet,
		Path:   "/test",
		Responses: map[int]route.ResponseDescriptor{
			200: {Description: "ok"},
		},
	},
	{
		Method: http.MethodPost,
		Path:   "/test",
		Responses: map[int]route.ResponseDescriptor{
			201: {Description: "created"},
		},
	},
}

func registerTestHeaders() {
	cors.ResetPathHeaders()
	cors.RegisterPathHeaders("/test", http.MethodGet, []string{"X-Custom"}, []string{"X-Result"})
	cors.RegisterPathHeaders("/test", http.MethodPost, []string{"X-Custom"}, []string{"X-Result"})
}

func setupRouter(m *cors.Middleware, routes []route.Options, next http.Handler) *mux.Router {
	router := mux.NewRouter()
	mw := m.Middleware(routes)
	router.Use(mw)
	for _, r := range routes {
		router.Handle(r.Path, next).Methods(r.Method, http.MethodOptions)
	}
	return router
}

func TestMiddleware_Disabled_NoOrigins(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "")
	called := false
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_AllowAll(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://anything.example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, "https://anything.example.com", rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "true", rec.Header().Get("Access-Control-Allow-Credentials"))
	assert.Equal(t, "300", rec.Header().Get("Access-Control-Max-Age"))
}

func TestMiddleware_ExactOriginMatch(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "https://allowed.com,https://other.com")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	t.Run("matching origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://allowed.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Equal(t, "https://allowed.com", rec.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("non-matching origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://evil.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
	})
}

func TestMiddleware_WildcardOriginMatch(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "https://*.example.com")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	t.Run("matching subdomain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://app.example.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Equal(t, "https://app.example.com", rec.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("non-matching domain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://evil.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
	})
}

func TestMiddleware_NoOriginHeader(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_PreflightReturns204(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	called := false
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.False(t, called, "next handler should not be called on preflight")
	assert.Equal(t, "https://example.com", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_PreflightInvalidOrigin(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "https://allowed.com")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://evil.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_PreflightValidMethod(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "https://example.com", rec.Header().Get("Access-Control-Allow-Origin"))
	allowMethods := rec.Header().Get("Access-Control-Allow-Methods")
	assert.Contains(t, allowMethods, http.MethodGet)
	assert.Contains(t, allowMethods, http.MethodPost)
}

func TestMiddleware_PreflightValidHeader(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", "X-Custom")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "https://example.com", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_PreflightInvalidMethod(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodDelete)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(
		t,
		rec.Header().Get("Access-Control-Allow-Origin"),
		"CORS headers should not be set for invalid method",
	)
}

func TestMiddleware_AllowHeaders(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", "X-Custom")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Contains(t, rec.Header().Get("Access-Control-Allow-Headers"), "X-Custom")
}

func TestMiddleware_PreflightInvalidHeader(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", "X-Not-Allowed")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(
		t,
		rec.Header().Get("Access-Control-Allow-Origin"),
		"CORS headers should not be set for invalid header",
	)
}

func TestMiddleware_NonPreflightPassesThrough(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	var gotMethod string
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, http.MethodGet, gotMethod)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestMiddleware_ExposeHeaders(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Contains(t, rec.Header().Get("Access-Control-Expose-Headers"), "X-Result")
}

func TestMiddleware_DefaultHeadersIncluded(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	t.Run("allow headers on preflight", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/test", nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		req.Header.Set("Access-Control-Request-Headers", requestid.Header+", "+locale.Header)
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		allowHeaders := rec.Header().Get("Access-Control-Allow-Headers")
		assert.Contains(t, allowHeaders, requestid.Header)
		assert.Contains(t, allowHeaders, locale.Header)
	})

	t.Run("expose headers on actual request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://example.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		exposeHeaders := rec.Header().Get("Access-Control-Expose-Headers")
		assert.Contains(t, exposeHeaders, requestid.Header)
		assert.Contains(t, exposeHeaders, locale.Header)
		assert.Contains(t, exposeHeaders, "Retry-After")
	})

	t.Run("a header declared in mixed case is allowed in lower case", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/test", nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		req.Header.Set("Access-Control-Request-Headers", "x-busypeople-client,x-busypeople-locale")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Equal(t, "https://example.com", rec.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, "x-busypeople-client, x-busypeople-locale", rec.Header().Get("Access-Control-Allow-Headers"))
	})
}

func TestMiddleware_NilInput_DefaultHeadersOnly(t *testing.T) {
	cors.ResetPathHeaders()
	m := newMiddleware(t, "*")
	routes := []route.Options{
		{
			Method: http.MethodGet,
			Path:   "/no-input",
			Input:  nil,
		},
	}
	router := setupRouter(m, routes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/no-input", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", requestid.Header+", "+locale.Header)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	allowHeaders := rec.Header().Get("Access-Control-Allow-Headers")
	assert.Contains(t, allowHeaders, requestid.Header)
	assert.Contains(t, allowHeaders, locale.Header)
	assert.NotContains(t, allowHeaders, "X-Custom")
}

func TestMiddleware_MultiplePaths(t *testing.T) {
	cors.ResetPathHeaders()
	cors.RegisterPathHeaders("/alpha", http.MethodGet, []string{"X-Custom"}, []string{"X-Result"})

	m := newMiddleware(t, "*")
	routes := []route.Options{
		{
			Method: http.MethodGet,
			Path:   "/alpha",
			Responses: map[int]route.ResponseDescriptor{
				200: {Description: "ok"},
			},
		},
		{
			Method: http.MethodPost,
			Path:   "/beta",
		},
	}

	var gotPath string
	router := setupRouter(m, routes, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
	}))

	t.Run("alpha allow headers on preflight", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/alpha", nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		req.Header.Set("Access-Control-Request-Headers", "X-Custom")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Contains(t, rec.Header().Get("Access-Control-Allow-Headers"), "X-Custom")
	})

	t.Run("alpha expose headers on actual request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/alpha", nil)
		req.Header.Set("Origin", "https://example.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Equal(t, "/alpha", gotPath)
		assert.Contains(t, rec.Header().Get("Access-Control-Expose-Headers"), "X-Result")
	})

	t.Run("beta no custom headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/beta", nil)
		req.Header.Set("Origin", "https://example.com")
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "X-Custom")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.NotContains(t, rec.Header().Get("Access-Control-Allow-Headers"), "X-Custom")
	})
}

func TestMiddleware_PaginationOutput_ExposeHeaders(t *testing.T) {
	cors.ResetPathHeaders()
	m := newMiddleware(t, "*")
	routes := []route.Options{
		{
			Method:           http.MethodGet,
			Path:             "/paginated",
			PaginationOutput: true,
			Responses: map[int]route.ResponseDescriptor{
				200: {Description: "ok"},
				206: {Description: "partial"},
			},
		},
	}
	router := setupRouter(m, routes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/paginated", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	exposeHeaders := rec.Header().Get("Access-Control-Expose-Headers")
	assert.Contains(t, exposeHeaders, "Accept-Ranges")
	assert.Contains(t, exposeHeaders, "Content-Range")
	assert.Contains(t, exposeHeaders, "Link")
}

func TestMiddleware_NoPaginationOutput_NoExtraPaginationHeaders(t *testing.T) {
	cors.ResetPathHeaders()
	m := newMiddleware(t, "*")
	routes := []route.Options{
		{
			Method: http.MethodGet,
			Path:   "/normal",
			Responses: map[int]route.ResponseDescriptor{
				200: {Description: "ok"},
			},
		},
	}
	router := setupRouter(m, routes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/normal", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	exposeHeaders := rec.Header().Get("Access-Control-Expose-Headers")
	assert.NotContains(t, exposeHeaders, "Accept-Ranges")
	assert.NotContains(t, exposeHeaders, "Content-Range")
	assert.NotContains(t, exposeHeaders, "Link")
}

func TestMiddleware_NoResponses_NoExposeHeaders(t *testing.T) {
	cors.ResetPathHeaders()
	cors.RegisterPathHeaders("/bare", http.MethodGet, []string{"X-Custom"}, nil)

	m := newMiddleware(t, "*")
	routes := []route.Options{
		{
			Method: http.MethodGet,
			Path:   "/bare",
		},
	}
	router := setupRouter(m, routes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/bare", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Empty(t, rec.Header().Get("Access-Control-Expose-Headers"))
}

func TestMiddleware_PreflightDefaultHeaderAllowed(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "*")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodOptions, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	req.Header.Set("Access-Control-Request-Headers", requestid.Header)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "https://example.com", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestDebug_NoLogsWhenDisabled(t *testing.T) {
	registerTestHeaders()
	core, logs := observer.New(zapcore.DebugLevel)
	t.Setenv("CORS_ORIGINS", "*")
	t.Setenv("CORS_MAX_AGE", "300")
	m := cors.New(getConfig(t), zap.New(core))
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, "https://example.com", rec.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, 0, logs.Len(), "no debug logs should be emitted when debug is disabled")
}

func TestDebug_LogsOriginMatch(t *testing.T) {
	tests := []struct {
		name    string
		origins string
		origin  string
		message string
	}{
		{"allow all", "*", "https://example.com", "allowAll is true, match"},
		{"exact match", "https://example.com", "https://example.com", "simple match"},
		{"wildcard match", "https://*.example.com", "https://app.example.com", "wildcard match"},
		{"no origin header", "*", "", "no origin, no match"},
		{"no match", "https://allowed.com", "https://evil.com", "no match, no match"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registerTestHeaders()
			m, logs := newDebugMiddleware(t, tt.origins)
			router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			_ = rec
			require.GreaterOrEqual(t, logs.Len(), 1)
			assert.Equal(t, tt.message, logs.All()[0].Message)
			assert.Equal(t, "matching origin", logs.All()[0].ContextMap()["step"])
		})
	}
}

func TestDebug_LogsDisabledCors(t *testing.T) {
	registerTestHeaders()
	m, logs := newDebugMiddleware(t, "")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	_ = rec
	require.Equal(t, 1, logs.Len())
	assert.Equal(t, "CORS disabled, no match", logs.All()[0].Message)
}

func TestDebug_LogsRequestValidation(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		headers string
		message string
	}{
		{"no method no headers", "", "", "valid"},
		{"valid method", http.MethodGet, "", "valid"},
		{"invalid method", http.MethodDelete, "", "method not allowed, invalid"},
		{"invalid header", http.MethodGet, "X-Not-Allowed", "header not allowed, invalid"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registerTestHeaders()
			m, logs := newDebugMiddleware(t, "*")
			router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

			req := httptest.NewRequest(http.MethodOptions, "/test", nil)
			req.Header.Set("Origin", "https://example.com")
			if tt.method != "" {
				req.Header.Set("Access-Control-Request-Method", tt.method)
			}
			if tt.headers != "" {
				req.Header.Set("Access-Control-Request-Headers", tt.headers)
			}
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			_ = rec
			validationLogs := logs.FilterField(zap.String("step", "validating request"))
			require.GreaterOrEqual(t, validationLogs.Len(), 1)
			assert.Equal(t, tt.message, validationLogs.All()[0].Message)
		})
	}
}

func TestMiddleware_DuplicateOrigins_Compacted(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "https://a.com,https://a.com,https://b.com")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://a.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, "https://a.com", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_OriginsWithSpaces_Trimmed(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, " https://a.com , https://b.com ")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("Origin", "https://a.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, "https://a.com", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestMiddleware_MixedExactAndWildcard(t *testing.T) {
	registerTestHeaders()
	m := newMiddleware(t, "https://exact.com,https://*.wild.com")
	router := setupRouter(m, testRoutes, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	t.Run("exact match", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://exact.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Equal(t, "https://exact.com", rec.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("wildcard match", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Origin", "https://app.wild.com")
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		assert.Equal(t, "https://app.wild.com", rec.Header().Get("Access-Control-Allow-Origin"))
	})
}

func TestMiddleware_AddCors_UnknownPathDoesNotCrash(t *testing.T) {
	registerTestHeaders()
	m, logs := newDebugMiddleware(t, "*")
	noop := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	mw := m.Middleware(testRoutes)
	router := mux.NewRouter()
	router.Use(mw)
	router.Handle("/test", noop).Methods(http.MethodGet, http.MethodOptions)
	router.Handle("/other", noop).Methods(http.MethodGet)

	req := httptest.NewRequest(http.MethodGet, "/other", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	corsLogs := logs.FilterField(zap.String("step", "sending cors"))
	if corsLogs.Len() > 0 {
		assert.Equal(t, "not a known path", corsLogs.All()[0].Message)
	}
}

func TestDebug_LogsUnknownPath(t *testing.T) {
	registerTestHeaders()
	m, logs := newDebugMiddleware(t, "*")
	noop := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})

	// CORS config only knows about /test, but mux also serves /unknown.
	mw := m.Middleware(testRoutes)
	router := mux.NewRouter()
	router.Use(mw)
	router.Handle("/test", noop).Methods(http.MethodGet, http.MethodOptions)
	router.Handle("/unknown", noop).Methods(http.MethodGet, http.MethodOptions)

	req := httptest.NewRequest(http.MethodOptions, "/unknown", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	_ = rec
	validationLogs := logs.FilterField(zap.String("step", "validating request"))
	require.GreaterOrEqual(t, validationLogs.Len(), 1)
	assert.Equal(t, "not a known path, invalid", validationLogs.All()[0].Message)
}
