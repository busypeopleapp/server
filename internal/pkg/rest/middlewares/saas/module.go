// Package saas holds the SaaS middleware, and the auth embed of the routes
// a SaaS calls with a signed token. See README.md.
package saas

import (
	"context"
	"net/http"

	"go.uber.org/fx"

	saasPkg "busypeople.tech/server/internal/pkg/saas"
)

// HeaderName is the header a SaaS sends its token in. It is not the
// Authorization header, which carries the sessions of users.
const HeaderName = "X-Saas-Token"

var ctxVerifierValue = ctxValueKey("saas_verifier")

type ctxValueKey string

// Module is the fx module for the saas middleware.
var Module = fx.Module("middlewares/saas",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*saasPkg.Instance)),
	)),
	fx.Invoke(func(*Middleware) {}),
)

// Middleware is the SaaS middleware: it gives the routes the verifier of
// the SaaS tokens, which [AuthenticatedSaaS] calls.
type Middleware struct {
	verifier Verifier
}

// New creates the SaaS middleware.
func New(v Verifier) *Middleware {
	return &Middleware{verifier: v}
}

// Middleware returns an HTTP middleware that puts the verifier of the SaaS
// tokens in the request context. It verifies nothing itself: only the
// routes embedding [AuthenticatedSaaS] do.
func (m *Middleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithVerifier(r.Context(), m.verifier)))
	})
}

// WithVerifier returns a context with the verifier of the SaaS tokens.
func WithVerifier(ctx context.Context, v Verifier) context.Context {
	return context.WithValue(ctx, ctxVerifierValue, v)
}

// GetVerifier returns the verifier of the SaaS tokens of a context, nil
// without one.
func GetVerifier(ctx context.Context) Verifier {
	v, _ := ctx.Value(ctxVerifierValue).(Verifier)
	return v
}
