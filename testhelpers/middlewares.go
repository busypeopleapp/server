package testhelpers

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/pkg/types"
)

// RequestIDContext returns a context derived from base with the given request
// ID set, as if an incoming HTTP request carrying X-Request-ID had passed
// through the requestid middleware.
func RequestIDContext(ctx context.Context, t testing.TB, id types.IDV7) context.Context {
	t.Helper()

	captured := &capturedCtx{}
	handler := requestid.Middleware(http.HandlerFunc(captured.serveHTTP))

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	req.Header.Set(requestid.Header, id.String())
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.NotNil(t, captured.ctx)
	return captured.ctx
}

// RemoteAddrContext returns a context derived from base with the given client
// IP set, as if a request from that address had passed through the
// remoteaddr middleware. An empty ip records a zero address.
func RemoteAddrContext(ctx context.Context, t testing.TB, ip string) context.Context {
	t.Helper()

	captured := &capturedCtx{}
	handler := remoteaddr.New(nil, "", nil).Middleware(http.HandlerFunc(captured.serveHTTP))

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	req.RemoteAddr = ""
	if ip != "" {
		req.RemoteAddr = net.JoinHostPort(ip, "1234")
	}
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.NotNil(t, captured.ctx)
	return captured.ctx
}

// capturedCtx records the request context observed by an [http.Handler].
type capturedCtx struct {
	ctx context.Context
}

func (c *capturedCtx) serveHTTP(_ http.ResponseWriter, r *http.Request) {
	c.ctx = r.Context()
}
