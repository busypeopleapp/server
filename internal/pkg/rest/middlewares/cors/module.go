// Package cors holds the CORS middleware.
package cors

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gorilla/mux"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/config"
)

// Module is the fx module for the cors middleware.
var Module = fx.Module("middlewares/cors",
	fx.Provide(newConfig),
	fx.Provide(New),
	fx.Invoke(func(*Middleware) {}),
)

// Middleware handles CORS preflight and response headers.
type Middleware struct {
	allowAll               bool
	allowedOrigins         []string
	allowedOriginsWildcard []string
	debug                  bool
	disabled               bool
	logger                 *zap.Logger
	maxAge                 uint16
}

// New creates a CORS middleware from the given configuration.
func New(cfg Config, logger *zap.Logger) *Middleware {
	allowAll := false
	disabled := false
	var allowedOrigins []string
	var allowedOriginsWildcard []string

	if len(cfg.AllowedOrigins) == 0 {
		disabled = true
	} else {
		for _, origin := range cfg.AllowedOrigins {
			origin = strings.TrimSpace(origin)
			if origin == "*" {
				allowAll = true
				allowedOrigins = nil
				break
			}
			if strings.Contains(origin, "*") {
				allowedOriginsWildcard = append(allowedOriginsWildcard, origin)
			} else {
				allowedOrigins = append(allowedOrigins, origin)
			}
		}
		slices.Sort(allowedOrigins)
		slices.Sort(allowedOriginsWildcard)
	}

	return &Middleware{
		allowAll:               allowAll,
		allowedOrigins:         slices.Compact(allowedOrigins),
		allowedOriginsWildcard: slices.Compact(allowedOriginsWildcard),
		debug:                  cfg.Debug,
		disabled:               disabled,
		logger:                 log.ComponentLogger(logger, "middlewares", "cors"),
		maxAge:                 cfg.MaxAge,
	}
}

// Middleware returns a mux.MiddlewareFunc that applies CORS headers for the given routes.
func (c *Middleware) Middleware(routes []route.Options) mux.MiddlewareFunc {
	cfg := getPathConfig(routes)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.validOrigin(r) && c.validRequest(r, cfg) {
				c.addCors(w, r, cfg)
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// newConfig parses the CORS configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("CORS")
}
