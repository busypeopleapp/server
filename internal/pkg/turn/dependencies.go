package turn

import (
	"context"

	"busypeople.tech/server/internal/pkg/metrics/exporter"
)

// Metrics is the metrics server of the TURN server.
type Metrics interface {
	Apply(ctx context.Context, cfg exporter.Config)
}
