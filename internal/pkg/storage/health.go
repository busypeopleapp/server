package storage

import (
	"context"
	"sync"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/health"
)

// CheckHealth probes every storage, the default one or not: each must have
// a live driver that answers. Files live in all of them, so one that fails
// makes its files unreachable, but the server still serves the rest: it is
// yellow at worst. It is also yellow when there is no storage, or no default
// one, as uploads then fail. The result is served again for cacheTTL:
// probing object storage on each readiness probe would cost requests.
func (i *Instance) CheckHealth(ctx context.Context, cacheTTL time.Duration) health.Result {
	i.healthMtx.Lock()
	defer i.healthMtx.Unlock()
	if i.healthLast != nil && time.Since(i.healthAt) < cacheTTL {
		return *i.healthLast
	}

	res := i.checkHealth(ctx)
	// A canceled probe says nothing about the storages: not kept.
	if ctx.Err() == nil {
		i.healthAt, i.healthLast = time.Now(), &res
	}
	return res
}

// storageHealth is the health of one storage, in the check's details.
type storageHealth struct {
	ID        string        `json:"id"`
	Type      string        `json:"type"`
	Default   bool          `json:"default"`
	Status    health.Status `json:"status"`
	Error     string        `json:"error,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
}

// healthProbePath is the path whose existence is asked to each storage: the
// answer does not matter, only that the storage answers.
const healthProbePath = ".busypeople-health-check"

// checkHealth probes the storages, in parallel.
func (i *Instance) checkHealth(ctx context.Context) health.Result {
	rows, err := i.db.Read().GetRepository().SelectAllStorages(ctx)
	if err != nil {
		return health.Yellow("the storages cannot be listed", map[string]any{"error": err.Error()})
	}
	if len(rows) == 0 {
		return health.Yellow("no storage is configured: uploads fail", nil)
	}

	results := make([]storageHealth, len(rows))
	var wg sync.WaitGroup
	for idx, row := range rows {
		wg.Go(func() {
			results[idx] = i.probe(ctx, row)
		})
	}
	wg.Wait()

	byName := make(map[string]storageHealth, len(rows))
	failed, hasDefault := 0, false
	for _, r := range results {
		hasDefault = hasDefault || r.Default
		if r.Status != health.StatusGreen {
			failed++
		}
	}
	for idx, row := range rows {
		byName[row.Name] = results[idx]
	}
	details := map[string]any{"storages": byName}

	switch {
	case failed > 0:
		return health.Yellow("some storages do not answer: their files are unreachable", details)
	case !hasDefault:
		return health.Yellow("no storage is the default: uploads fail", details)
	default:
		return health.Green(details)
	}
}

// probe asks a storage whether the probe path exists.
func (i *Instance) probe(ctx context.Context, row *repository.Storage) storageHealth {
	res := storageHealth{
		ID:      row.ID.String(),
		Type:    string(row.Type),
		Default: row.IsDefault,
		Status:  health.StatusGreen,
	}
	drv, err := i.Driver(row.ID)
	if err != nil {
		res.Status, res.Error = health.StatusYellow, err.Error()
		return res
	}
	start := time.Now()
	_, err = drv.Exists(ctx, healthProbePath)
	res.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		res.Status, res.Error = health.StatusYellow, err.Error()
	}
	return res
}

// newHealthCheck registers the storages' health check.
func newHealthCheck(i *Instance, settings HealthSettings) health.Check {
	return health.Check{Name: "storage", Func: func(ctx context.Context) health.Result {
		return i.CheckHealth(ctx, settings.StorageCacheTTL(ctx))
	}}
}
