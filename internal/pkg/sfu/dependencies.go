package sfu

import (
	"context"

	"busypeople.tech/server/internal/pkg/metrics/exporter"
)

// Metrics is the metrics server of the SFU server.
type Metrics interface {
	Apply(ctx context.Context, cfg exporter.Config)
}
