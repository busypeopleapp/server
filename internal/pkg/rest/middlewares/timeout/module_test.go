package timeout_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
	"busypeople.tech/server/internal/pkg/rest/route"
)

func cfg(defaultTimeout, readTimeout time.Duration) timeout.Config {
	return timeout.Config{
		Default:     defaultTimeout,
		ReadDefault: readTimeout,
	}
}

func TestGetReadContext_WithReadContext(t *testing.T) {
	readCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// Since ctxReadContextValue is unexported, we go through the middleware.
	var hasDeadline bool
	handler := timeout.Middleware(nil, cfg(time.Second, 500*time.Millisecond))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			captured := timeout.GetReadContext(r.Context())
			_, hasDeadline = captured.Deadline()
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req = req.WithContext(readCtx)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	assert.True(t, hasDeadline)
}

func TestGetReadContext_WithoutReadContext(t *testing.T) {
	ctx := t.Context()
	got := timeout.GetReadContext(ctx)
	assert.Equal(t, ctx, got)
}

func TestMiddleware_SetsReadAndRequestContexts(t *testing.T) {
	var requestDeadline, readDeadline time.Time
	var requestHasDeadline, readHasDeadline bool

	handler := timeout.Middleware(nil, cfg(5*time.Second, 2*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			requestDeadline, requestHasDeadline = r.Context().Deadline()
			readCtx := timeout.GetReadContext(r.Context())
			readDeadline, readHasDeadline = readCtx.Deadline()
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	assert.True(t, requestHasDeadline)
	assert.True(t, readHasDeadline)
	assert.False(t, readDeadline.After(requestDeadline),
		"read deadline (%v) should not be after request deadline (%v)", readDeadline, requestDeadline)
}

func TestMiddleware_ReadTimeoutExpires(t *testing.T) {
	var readErr, readCause error

	handler := timeout.Middleware(nil, cfg(5*time.Second, 50*time.Millisecond))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			readCtx := timeout.GetReadContext(r.Context())
			<-readCtx.Done()
			readErr = readCtx.Err()
			readCause = context.Cause(readCtx)
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.ErrorIs(t, readErr, context.DeadlineExceeded)
	require.ErrorIs(t, readCause, timeout.ErrReadTimeout)
}

func TestMiddleware_ReadTimeoutDoesNotCancelRequestContext(t *testing.T) {
	var requestAliveAfterReadTimeout bool

	handler := timeout.Middleware(nil, cfg(5*time.Second, 50*time.Millisecond))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			readCtx := timeout.GetReadContext(r.Context())
			<-readCtx.Done()
			// Check request context immediately after read timeout fires.
			requestAliveAfterReadTimeout = r.Context().Err() == nil
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	assert.True(t, requestAliveAfterReadTimeout,
		"request context should still be alive after read timeout")
}

func TestMiddleware_RequestTimeoutExpires(t *testing.T) {
	var reqErr, reqCause error

	handler := timeout.Middleware(nil, cfg(50*time.Millisecond, 20*time.Millisecond))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			reqCtx := r.Context()
			<-reqCtx.Done()
			reqErr = reqCtx.Err()
			reqCause = context.Cause(reqCtx)
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.ErrorIs(t, reqErr, context.DeadlineExceeded)
	require.ErrorIs(t, reqCause, timeout.ErrTimeout)
}

func TestMiddleware_RequestTimeoutAlsoCancelsReadContext(t *testing.T) {
	var readErr, readCause error

	handler := timeout.Middleware(nil, cfg(50*time.Millisecond, 5*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			readCtx := timeout.GetReadContext(r.Context())
			<-readCtx.Done()
			readErr = readCtx.Err()
			readCause = context.Cause(readCtx)
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	// Read context is a child of request context, so it gets cancelled too.
	require.Error(t, readErr)
	// The cause is ErrTimeout (from the parent request context), not ErrReadTimeout.
	require.ErrorIs(t, readCause, timeout.ErrTimeout)
}

func TestMiddleware_PerRouteReadTimeout(t *testing.T) {
	routes := []route.Options{
		{
			Path:        "/custom",
			Method:      http.MethodPost,
			ReadTimeout: 100 * time.Millisecond,
		},
	}

	var readDeadline time.Time
	var readHasDeadline bool

	handler := timeout.Middleware(routes, cfg(5*time.Second, 2*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			readCtx := timeout.GetReadContext(r.Context())
			readDeadline, readHasDeadline = readCtx.Deadline()
		}),
	)

	router := mux.NewRouter()
	router.Handle("/custom", handler).Methods(http.MethodPost)

	req := httptest.NewRequest(http.MethodPost, "/custom", nil)
	router.ServeHTTP(httptest.NewRecorder(), req)

	require.True(t, readHasDeadline)
	untilDeadline := time.Until(readDeadline)
	assert.Less(t, untilDeadline, time.Second,
		"per-route read timeout should be ~100ms, got %v until deadline", untilDeadline)
}

func TestMiddleware_PerRouteRequestTimeout(t *testing.T) {
	routes := []route.Options{
		{
			Path:    "/custom",
			Method:  http.MethodPost,
			Timeout: 200 * time.Millisecond,
		},
	}

	var requestDeadline time.Time
	var requestHasDeadline bool

	handler := timeout.Middleware(routes, cfg(5*time.Second, 2*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			requestDeadline, requestHasDeadline = r.Context().Deadline()
		}),
	)

	router := mux.NewRouter()
	router.Handle("/custom", handler).Methods(http.MethodPost)

	req := httptest.NewRequest(http.MethodPost, "/custom", nil)
	router.ServeHTTP(httptest.NewRecorder(), req)

	require.True(t, requestHasDeadline)
	untilDeadline := time.Until(requestDeadline)
	assert.Less(t, untilDeadline, time.Second,
		"per-route request timeout should be ~200ms, got %v until deadline", untilDeadline)
}

func TestMiddleware_UnmatchedRouteFallsBackToDefaults(t *testing.T) {
	routes := []route.Options{
		{
			Path:        "/other",
			Method:      http.MethodGet,
			Timeout:     100 * time.Millisecond,
			ReadTimeout: 50 * time.Millisecond,
		},
	}

	var requestDeadline, readDeadline time.Time

	handler := timeout.Middleware(routes, cfg(3*time.Second, 1*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			requestDeadline, _ = r.Context().Deadline()
			readCtx := timeout.GetReadContext(r.Context())
			readDeadline, _ = readCtx.Deadline()
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	router.ServeHTTP(httptest.NewRecorder(), req)

	assert.Greater(t, time.Until(requestDeadline), 2*time.Second,
		"unmatched route should use default request timeout")
	assert.Greater(t, time.Until(readDeadline), 500*time.Millisecond,
		"unmatched route should use default read timeout")
}

func TestMiddleware_NoPathTemplateFallsBackToDefaults(t *testing.T) {
	routes := []route.Options{
		{
			Path:        "/other",
			Timeout:     100 * time.Millisecond,
			ReadTimeout: 50 * time.Millisecond,
		},
	}

	var requestDeadline, readDeadline time.Time

	handler := timeout.Middleware(routes, cfg(3*time.Second, 1*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			requestDeadline, _ = r.Context().Deadline()
			readCtx := timeout.GetReadContext(r.Context())
			readDeadline, _ = readCtx.Deadline()
		}),
	)

	// Register a route without a path template so GetPathTemplate() errors.
	router := mux.NewRouter()
	router.NewRoute().Handler(handler)

	req := httptest.NewRequest(http.MethodGet, "/anything", nil)
	router.ServeHTTP(httptest.NewRecorder(), req)

	assert.Greater(t, time.Until(requestDeadline), 2*time.Second,
		"no path template should use default request timeout")
	assert.Greater(t, time.Until(readDeadline), 500*time.Millisecond,
		"no path template should use default read timeout")
}

func TestMiddleware_ReadContextIsChildOfRequestContext(t *testing.T) {
	var readDL, reqDL time.Time
	var readHasDL, reqHasDL bool
	var distinct bool

	handler := timeout.Middleware(nil, cfg(5*time.Second, 2*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			reqCtx := r.Context()
			readCtx := timeout.GetReadContext(r.Context())
			distinct = readCtx != reqCtx
			readDL, readHasDL = readCtx.Deadline()
			reqDL, reqHasDL = reqCtx.Deadline()
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler)
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.True(t, readHasDL)
	require.True(t, reqHasDL)
	assert.True(t, distinct)
	assert.False(t, readDL.After(reqDL))
}

func TestMiddleware_NilRoutesFallsBackToDefaults(t *testing.T) {
	var requestDeadline, readDeadline time.Time

	handler := timeout.Middleware(nil, cfg(3*time.Second, 1*time.Second))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			requestDeadline, _ = r.Context().Deadline()
			readCtx := timeout.GetReadContext(r.Context())
			readDeadline, _ = readCtx.Deadline()
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	// No mux route context at all (cur == nil), so defaults are used.
	assert.Greater(t, time.Until(requestDeadline), 2*time.Second,
		"nil mux route should use default request timeout")
	assert.Greater(t, time.Until(readDeadline), 500*time.Millisecond,
		"nil mux route should use default read timeout")
}
