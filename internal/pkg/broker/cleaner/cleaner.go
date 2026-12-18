package cleaner

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// startCleaner runs the outbox retention sweep on a ticker until
// `runningCtx` is cancelled.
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
	i.logger.Info("outbox cleaner started")
}

// stopCleaner halts the cleaner goroutine.
func (i *Instance) stopCleaner(_ context.Context) {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}

// CleanupOnce reads the configured retention setting, derives the
// cutoff and deletes older published / fatal rows. Errors are logged
// and swallowed so the loop keeps running. Exported so tests can
// drive a single sweep without the ticker.
func (i *Instance) CleanupOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, cleanerBatchTimeout)
	defer cancel()

	days, err := i.settings.GetUint16(ctx, settingsCategory, settingsOutboxRetentionDays)
	if err != nil {
		i.logger.Error("failed to read outbox retention setting", zap.Error(err))
		return
	}
	if days == 0 {
		// Defensive: the setting validator forbids 0, but if a
		// migration ever changes that, treat 0 as "no retention" so
		// the sweep doesn't drop every retained row.
		return
	}

	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)

	n, err := i.deleteOutboxBefore(ctx, cutoff)
	if err != nil {
		i.logger.Error("failed to clean old outbox rows", zap.Error(err))
		return
	}
	if n > 0 {
		CleanerDeletedTotal.Add(float64(n))
		i.logger.Info("cleaned old outbox rows",
			zap.Int64("count", n),
			zap.Time("cutoff", cutoff),
		)
	}
}

// deleteOutboxBefore removes published or fatal rows with
// `created_at < t` and returns the count. Internal — exposed only
// via the cleaner.
func (i *Instance) deleteOutboxBefore(ctx context.Context, t time.Time) (int64, error) {
	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository()).
		DeleteOutboxBefore(ctx, t)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete old outbox rows")
		return 0, db.Error(err)
	}
	return n, nil
}
