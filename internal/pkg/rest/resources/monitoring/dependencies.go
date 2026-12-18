package monitoring

import (
	"context"

	"busypeople.tech/server/internal/pkg/health"
)

// HealthChecker runs the health checks of the modules.
type HealthChecker interface {
	Run(ctx context.Context) health.Report
}
