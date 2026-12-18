package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-http-utils/headers"
	redis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
)

// The counters of these tests are kept by a real cache store, on an
// in-memory Redis whose clock the tests move.
func TestMiddleware_FixedWindow(t *testing.T) {
	t.Run("a request every 10 seconds is never blocked: the count restarts each minute", func(t *testing.T) {
		serve, mr := windowInstance(t)

		remaining := make([]string, 0, 16)
		for range 16 {
			rec := serve()
			require.Equal(t, http.StatusOK, rec.Code)
			remaining = append(remaining, rec.Header().Get(headers.XRatelimitRemaining))
			key := "ratelimit:anonymous:192-0-2-1:general"
			require.Positive(t, mr.TTL(key), "the counter always expires")
			mr.FastForward(10 * time.Second)
		}
		assert.Equal(t, []string{
			"9", "8", "7", "6", "5", "4",
			"9", "8", "7", "6", "5", "4",
			"9", "8", "7", "6",
		}, remaining)
	})

	t.Run("a blocked client is let in again when its window ends", func(t *testing.T) {
		serve, mr := windowInstance(t)

		for range 10 {
			require.Equal(t, http.StatusOK, serve().Code)
		}
		mr.FastForward(20 * time.Second)
		// Still asking: those requests must not keep the window open.
		for range 20 {
			mr.FastForward(time.Second)
			require.Equal(t, http.StatusTooManyRequests, serve().Code)
		}
		rec := serve()
		require.Equal(t, http.StatusTooManyRequests, rec.Code)
		reset, err := strconv.ParseInt(rec.Header().Get(headers.XRatelimitReset), 10, 64)
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now().Add(20*time.Second), time.Unix(reset, 0), 2*time.Second,
			"the reset is when the window ends, not a minute from now")

		mr.FastForward(20 * time.Second)
		rec = serve()
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "9", rec.Header().Get(headers.XRatelimitRemaining))
	})
}

// windowInstance is a middleware limiting anonymous requests to 10 a
// minute, counting in an in-memory Redis, and a func serving one request
// from 192.0.2.1 through it.
func windowInstance(t *testing.T) (func() *httptest.ResponseRecorder, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	store := cachestore.NewStore(client, "", zap.NewNop())
	store.SetOnline(true)

	m := ratelimit.New(ratelimit.Config{Enabled: true, Anonymous: 10, Authenticated: 20}, store, zap.NewNop())
	handler := remoteaddr.New(nil, "", nil).Middleware(m.Middleware(nil)(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	))
	return func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		req.RemoteAddr = "192.0.2.1:12345"
		handler.ServeHTTP(rec, req)
		return rec
	}, mr
}
