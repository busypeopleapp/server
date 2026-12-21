// Package appversion holds the middleware refusing the apps older than
// the instance's minimum versions. See README.md.
package appversion

import (
	"net/http"

	"github.com/gorilla/mux"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/appversions"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

// Module is the fx module for the appversion middleware.
var Module = fx.Module("middlewares/appversion",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*appversions.Instance)),
	)),
	fx.Invoke(func(*Middleware) {}),
)

// Middleware refuses the requests of apps older than the minimum version
// of their kind.
type Middleware struct {
	checker Checker
	logger  *zap.Logger
}

// New creates the middleware.
func New(c Checker, logger *zap.Logger) *Middleware {
	return &Middleware{checker: c, logger: log.ComponentLogger(logger, "middlewares", "appversion")}
}

// Middleware returns an HTTP middleware answering 426 AppUpdateRequired,
// with the app's kind and its minimum version, to a request whose
// [auth.ClientHeader] names an app older than the minimum of its kind.
// The routes of routes marked [route.WithAnyAppVersion] are never refused,
// matched by name (their method and path).
func (m *Middleware) Middleware(routes []route.Options) mux.MiddlewareFunc {
	exempt := make(map[string]bool)
	for _, r := range routes {
		if r.AnyAppVersion {
			exempt[r.Name] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get(auth.ClientHeader)
			if header == "" {
				next.ServeHTTP(w, r)
				return
			}
			if cur := mux.CurrentRoute(r); cur != nil && exempt[cur.GetName()] {
				next.ServeHTTP(w, r)
				return
			}
			refusal, refused := m.checker.Check(r.Context(), header)
			if !refused {
				next.ServeHTTP(w, r)
				return
			}
			err := resterrors.NewAppUpdateRequired().WithAppUpdate(string(refusal.Kind), refusal.MinVersion)
			if sendErr := err.Send(r.Context(), w); sendErr != nil {
				m.logger.Warn("failed to send an app update error", zap.Error(sendErr))
			}
		})
	}
}
