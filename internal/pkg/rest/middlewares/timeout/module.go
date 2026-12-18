// Package timeout is a middleware that handles request timeouts (read and write).
package timeout

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"busypeople.tech/server/internal/pkg/rest/route"
)

var (
	ctxReadContextValue = ctxValueKey("read context")
)

type ctxValueKey string

var (
	// ErrReadTimeout is the cause set on the read context when the read deadline expires.
	ErrReadTimeout = errors.New("timeout while reading request")
	// ErrTimeout is the cause set on the request context when the request deadline expires.
	ErrTimeout = errors.New("timeout while handling request")
)

// Middleware returns a mux middleware that enforces per-request timeouts.
// It creates two contexts: a read context (for body parsing) and a request
// context (for the full handler lifetime), each with their own deadline.
func Middleware(routes []route.Options, cfg Config) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			timeout, readTimeout := getTimeouts(r, routes, cfg.Default, cfg.ReadDefault)

			requestCtx, requestCancel := context.WithTimeoutCause(r.Context(), timeout, ErrTimeout)
			defer requestCancel()

			readCtx, readCancel := context.WithTimeoutCause(requestCtx, readTimeout, ErrReadTimeout)
			defer readCancel()

			requestCtx = context.WithValue(requestCtx, ctxReadContextValue, readCtx)

			next.ServeHTTP(w, r.WithContext(requestCtx))
		})
	}
}

// GetReadContext returns the read-phase context from the request context.
// If no read context was set, it returns the original context unchanged.
func GetReadContext(ctx context.Context) context.Context {
	readCtx, ok := ctx.Value(ctxReadContextValue).(context.Context)
	if ok {
		return readCtx
	}
	return ctx
}

func getTimeouts(
	r *http.Request,
	routes []route.Options,
	defaultTimeout time.Duration,
	defaultReadTimeout time.Duration,
) (time.Duration, time.Duration) {
	timeout := defaultTimeout
	readTimeout := defaultReadTimeout

	cur := mux.CurrentRoute(r)
	if cur == nil {
		return timeout, readTimeout
	}
	path, err := cur.GetPathTemplate()
	if err != nil {
		return timeout, readTimeout
	}

	for _, r := range routes {
		if r.Path == path {
			if r.Timeout != 0 {
				timeout = r.Timeout
			}
			if r.ReadTimeout != 0 {
				readTimeout = r.ReadTimeout
			}
			break
		}
	}
	return timeout, readTimeout
}
