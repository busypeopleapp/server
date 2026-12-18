package health

import (
	"context"
	"time"
)

// Settings gives the checker its durations, read at each run.
type Settings interface {
	// Timeout is how long a check may run: past it, it is red.
	Timeout(ctx context.Context) time.Duration
	// CacheTTL is how long a report is served again; 0 runs the checks
	// each time.
	CacheTTL(ctx context.Context) time.Duration
}
