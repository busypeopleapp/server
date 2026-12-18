package adminlogs

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// startCleaner runs the retention cleanup on a ticker until runningCtx is cancelled.
func (i *Instance) startCleaner() {
	i.cleanerTicker = time.NewTicker(cleanerInterval)
	go func() {
		for {
			select {
			case <-i.cleanerTicker.C:
				i.CleanupOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("admin logs cleaner started")
}

// stopCleaner halts the cleaner goroutine.
func (i *Instance) stopCleaner(_ context.Context) {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}

// CleanupOnce computes the cutoff from the configured retention and deletes
// older entries. Errors are logged and swallowed so the loop keeps running.
// Exported so tests can drive a single retention pass without the ticker.
func (i *Instance) CleanupOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, cleanerBatchTimeout)
	defer cancel()

	cutoff := time.Now().Add(-time.Duration(i.retentionDays) * 24 * time.Hour)

	n, err := i.deleteOlderThan(ctx, cutoff)
	if err != nil {
		i.logger.Error("failed to clean old admin logs", zap.Error(err))
		return
	}
	if n > 0 {
		EntriesCleanedTotal.Add(float64(n))
		i.logger.Info("cleaned old admin logs", zap.Int64("count", n))
	}
}

// deleteOlderThan removes entries created strictly before t and returns the
// number of rows deleted. Internal — exposed only via the cleaner.
func (i *Instance) deleteOlderThan(ctx context.Context, t time.Time) (int64, error) {
	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository()).DeleteAdminLogsBefore(ctx, t)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete old admin logs")
		return 0, db.Error(err)
	}
	return n, nil
}
