package ratelimit_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/go-http-utils/headers"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestNew_OnStart_RatelimitEnabledWithoutCache(t *testing.T) {
	t.Setenv("REST_RATELIMIT_ENABLED", "true")
	t.Setenv("REDIS_ENABLED", "false")

	_, mk := getInstance(t)

	err := mk.lc.Start(t.Context())
	require.ErrorIs(t, err, ratelimit.ErrCacheRequired)
}

func TestNew_OnStart_RatelimitEnabledWithCache(t *testing.T) {
	t.Setenv("REST_RATELIMIT_ENABLED", "true")
	t.Setenv("REDIS_ENABLED", "true")

	_, mk := getInstance(t)

	err := mk.lc.Start(t.Context())
	require.NoError(t, err)
}

func TestNew_OnStart_RatelimitDisabled(t *testing.T) {
	t.Setenv("REST_RATELIMIT_ENABLED", "false")
	t.Setenv("REDIS_ENABLED", "false")

	_, mk := getInstance(t)

	err := mk.lc.Start(t.Context())
	require.NoError(t, err)
}

func assertResetHeader(t *testing.T, rec *httptest.ResponseRecorder, in ...time.Duration) {
	t.Helper()
	want := time.Minute
	if len(in) > 0 {
		want = in[0]
	}
	raw := rec.Header().Get(headers.XRatelimitReset)
	require.NotEmpty(t, raw, "X-Ratelimit-Reset header should be set")
	ts, err := strconv.ParseInt(raw, 10, 64)
	require.NoError(t, err, "X-Ratelimit-Reset should be a valid integer")
	reset := time.Unix(ts, 0)
	assert.WithinDuration(t, time.Now().Add(want), reset, 5*time.Second)
}

func TestMiddleware_Disabled(t *testing.T) {
	t.Setenv("REST_RATELIMIT_ENABLED", "false")

	m, mk := getInstance(t)
	require.NoError(t, mk.lc.Start(t.Context()))

	called := false
	handler := m.Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	handler.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Empty(t, rec.Header().Get(headers.XRatelimitLimit))
}

func TestMiddleware_AnonymousAllowed(t *testing.T) {
	m, mk := getEnabledInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, mock.Anything).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(1))

	called := false
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	handler.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Equal(t, "10", rec.Header().Get(headers.XRatelimitLimit))
	assert.Equal(t, "9", rec.Header().Get(headers.XRatelimitRemaining))
	assertResetHeader(t, rec)
}

func TestMiddleware_CanceledRequestIsCounted(t *testing.T) {
	m, mk := getEnabledInstance(t)

	// The cache calls get a live context even though the request's is
	// canceled, so the request is still counted.
	live := mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil })
	mk.cache.EXPECT().TTL(live, mock.Anything).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(live, mock.Anything, time.Minute).Return(int64(11))

	called := false
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	handler.ServeHTTP(rec, req)

	assert.False(t, called)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
}

func TestMiddleware_AnonymousBlocked(t *testing.T) {
	m, mk := getEnabledInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, mock.Anything).Return(30 * time.Second)
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(11))

	called := false
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	rejected := testhelpers.MetricValue(t, "bp_rest_ratelimit_rejected_total", map[string]string{"user": "anonymous"})
	handler.ServeHTTP(rec, req)
	assert.InDelta(
		t,
		rejected+1,
		testhelpers.MetricValue(t, "bp_rest_ratelimit_rejected_total", map[string]string{"user": "anonymous"}),
		0,
	)

	assert.False(t, called)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "10", rec.Header().Get(headers.XRatelimitLimit))
	assert.Equal(t, "0", rec.Header().Get(headers.XRatelimitRemaining))
	assertResetHeader(t, rec, 30*time.Second)
	// Retry-After tells the seconds left in the window.
	retry, err := strconv.Atoi(rec.Header().Get(headers.RetryAfter))
	require.NoError(t, err)
	assert.InDelta(t, 30, retry, 1)
}

func TestMiddleware_AuthenticatedAllowed(t *testing.T) {
	m, mk := getEnabledInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, mock.Anything).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(5))

	called := false
	handler := m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx := authctx.WithUser(
		req.Context(),
		users.UserFromDB(&repository.User{ID: types.NewIDV7Random()}, nil, nil, nil, nil),
	)
	req = req.WithContext(ctx)
	handler.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Equal(t, "20", rec.Header().Get(headers.XRatelimitLimit))
	assert.Equal(t, "15", rec.Header().Get(headers.XRatelimitRemaining))
	assertResetHeader(t, rec)
}

func TestMiddleware_AuthenticatedBlocked(t *testing.T) {
	m, mk := getEnabledInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, mock.Anything).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(21))

	called := false
	handler := m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx := authctx.WithUser(
		req.Context(),
		users.UserFromDB(&repository.User{ID: types.NewIDV7Random()}, nil, nil, nil, nil),
	)
	req = req.WithContext(ctx)
	handler.ServeHTTP(rec, req)

	assert.False(t, called)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assertResetHeader(t, rec)
}

func TestMiddleware_AnonymousDisabledOnRoute(t *testing.T) {
	m, _ := getEnabledInstance(t)

	routes := []route.Options{
		{Path: "/test", RatelimitAnonymousDisabled: true},
	}

	called := false
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(routes)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	))

	router := mux.NewRouter()
	router.Handle("/test", handler).Methods(http.MethodGet)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	router.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Empty(t, rec.Header().Get(headers.XRatelimitLimit))
}

func TestMiddleware_AuthenticatedDisabledOnRoute(t *testing.T) {
	m, _ := getEnabledInstance(t)

	routes := []route.Options{
		{Path: "/test", RatelimitAuthenticatedDisabled: true},
	}

	called := false
	handler := m.Middleware(routes)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	)

	router := mux.NewRouter()
	router.Handle("/test", handler).Methods(http.MethodGet)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	ctx := authctx.WithUser(
		req.Context(),
		users.UserFromDB(&repository.User{ID: types.NewIDV7Random()}, nil, nil, nil, nil),
	)
	req = req.WithContext(ctx)
	router.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Empty(t, rec.Header().Get(headers.XRatelimitLimit))
}

func TestMiddleware_RouteOverridesLimits(t *testing.T) {
	m, mk := getEnabledInstance(t)

	routes := []route.Options{
		{Path: "/custom", RatelimitAnonymous: 5},
	}

	mk.cache.EXPECT().TTL(mock.Anything, mock.Anything).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(3))

	called := false
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(routes)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	))

	router := mux.NewRouter()
	router.Handle("/custom", handler).Methods(http.MethodGet)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/custom", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	router.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Equal(t, "5", rec.Header().Get(headers.XRatelimitLimit))
	assert.Equal(t, "2", rec.Header().Get(headers.XRatelimitRemaining))
	assertResetHeader(t, rec)
}

func TestMiddleware_ExactLimitNotBlocked(t *testing.T) {
	m, mk := getEnabledInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, mock.Anything).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(10))

	called := false
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}),
	))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	handler.ServeHTTP(rec, req)

	assert.True(t, called)
	assert.Equal(t, "0", rec.Header().Get(headers.XRatelimitRemaining))
	assertResetHeader(t, rec)
}

func TestMiddleware_UnknownIPWhenNoRemoteAddr(t *testing.T) {
	m, mk := getEnabledInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, mock.MatchedBy(func(key string) bool {
		return assert.Contains(t, key, "unknown-ip")
	})).Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(1))

	handler := m.Middleware(nil)(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}),
	)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = ""
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestCheckAuth_NilUser(t *testing.T) {
	m, _ := getInstance(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	res := m.CheckAuth(req, ratelimit.RequestSpecs{Authenticated: 10, Route: "test"})

	assert.Equal(t, ratelimit.CheckResult{}, res)
}

func TestCheckAnonymous_WithIP(t *testing.T) {
	m, mk := getInstance(t)

	mk.cache.EXPECT().TTL(mock.Anything, "ratelimit:anonymous:203.0.113.50:test").Return(time.Duration(0))
	mk.cache.EXPECT().Incr(mock.Anything, "ratelimit:anonymous:203.0.113.50:test", time.Minute).Return(int64(2))

	handler := remoteaddr.New(nil, "", nil).Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		res := m.CheckAnonymous(r, ratelimit.RequestSpecs{Anonymous: 10, Route: "test"})
		assert.Equal(t, uint32(10), res.Limit)
		assert.Equal(t, uint32(8), res.Remaining)
		assert.False(t, res.Blocked)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.50:12345"
	handler.ServeHTTP(httptest.NewRecorder(), req)
}

func TestGetLimits(t *testing.T) {
	t.Run("no matching route uses defaults", func(t *testing.T) {
		m, mk := getEnabledInstance(t)

		mk.cache.EXPECT().TTL(mock.Anything, mock.MatchedBy(func(key string) bool {
			return assert.Contains(t, key, "general")
		})).Return(time.Duration(0))
		mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(1))

		handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(nil)(
			http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}),
		))

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "192.0.2.1:12345"
		handler.ServeHTTP(rec, req)

		assert.Equal(t, "10", rec.Header().Get(headers.XRatelimitLimit))
	})

	t.Run("matching route without overrides uses general key", func(t *testing.T) {
		m, mk := getEnabledInstance(t)

		mk.cache.EXPECT().TTL(mock.Anything, mock.MatchedBy(func(key string) bool {
			return assert.Contains(t, key, "general")
		})).Return(time.Duration(0))
		mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(1))

		routes := []route.Options{
			{Path: "/api/no-override"},
		}

		handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(routes)(
			http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}),
		))

		router := mux.NewRouter()
		router.Handle("/api/no-override", handler).Methods(http.MethodGet)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/no-override", nil)
		req.RemoteAddr = "192.0.2.1:12345"
		router.ServeHTTP(rec, req)

		assert.Equal(t, "10", rec.Header().Get(headers.XRatelimitLimit))
	})

	t.Run("matching route uses route path as key", func(t *testing.T) {
		m, mk := getEnabledInstance(t)

		mk.cache.EXPECT().TTL(mock.Anything, mock.MatchedBy(func(key string) bool {
			return assert.Contains(t, key, "/api/test")
		})).Return(time.Duration(0))
		mk.cache.EXPECT().Incr(mock.Anything, mock.Anything, time.Minute).Return(int64(1))

		routes := []route.Options{
			{Path: "/api/test", RatelimitAnonymous: 50},
		}

		handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(routes)(
			http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}),
		))

		router := mux.NewRouter()
		router.Handle("/api/test", handler).Methods(http.MethodGet)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		req.RemoteAddr = "192.0.2.1:12345"
		router.ServeHTTP(rec, req)

		assert.Equal(t, "50", rec.Header().Get(headers.XRatelimitLimit))
	})
}
