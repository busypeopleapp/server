// Package monitoring provides health check endpoints for orchestration systems, monitoring platforms, and clients.
package monitoring

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

// ResourceID is the unique identifier for the monitoring resource.
const (
	ResourceID = "monitoring"
)

// Module is the fx module for the monitoring resource.
var Module = fx.Module("rest/routes/monitoring",
	fx.Provide(fx.Annotate(New, fx.From(new(*health.Checker)))),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the monitoring routes.
type Resources struct {
	health HealthChecker
	logger *zap.Logger
}

// New creates a new monitoring Resources. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(health HealthChecker, logger *zap.Logger) *Resources {
	return &Resources{
		health: health,
		logger: log.ComponentLogger(logger, "rest/routes", "monitoring"),
	}
}

// registerRoutes registers all monitoring routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterLivenessRoute(server)
	r.RegisterReadinessRoute(server)
	r.RegisterVersionRoute(server)
}
