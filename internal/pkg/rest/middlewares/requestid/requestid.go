// Package requestid is a middleware that handles requests identifier.
package requestid

import (
	"context"
	"net/http"

	"busypeople.tech/server/pkg/types"
)

var (
	// Header is the HTTP header name used to transmit the request identifier.
	Header = http.CanonicalHeaderKey("X-Request-ID")

	ctxValue = ctxValueKey("requestid")
)

type ctxValueKey string

// Middleware is an HTTP middleware that assigns a unique request identifier to each request.
var Middleware = func(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := getRequestValue(r)
		w.Header().Set(Header, id.String())
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxValue, id)))
	})
}

// Has tells if the given context has a request identifier.
func Has(ctx context.Context) bool {
	_, ok := ctx.Value(ctxValue).(types.IDV7)
	return ok
}

// Get returns the request identifier from context.
// If zeroIfMissing is true, it returns a zero IDV7 when no request ID is present
// instead of generating a random one.
func Get(ctx context.Context, zeroIfMissing ...bool) types.IDV7 {
	id, ok := ctx.Value(ctxValue).(types.IDV7)
	if ok {
		return id
	}
	if len(zeroIfMissing) > 0 && zeroIfMissing[0] {
		return types.IDV7{}
	}
	return types.NewIDV7Random()
}

func getRequestValue(r *http.Request) types.IDV7 {
	id := types.NewIDV7Random()

	provided := r.Header.Get(Header)
	if provided != "" {
		var err error
		id, err = types.NewIDV7(provided)
		if err != nil {
			id = types.NewIDV7Random()
		}
	}
	return id
}
