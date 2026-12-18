package projects

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// startActivitiesCleaner runs the activities retention sweep on a
// ticker until `runningCtx` is cancelled.
func (i *Instance) startActivitiesCleaner() {
	i.cleanerTicker = time.NewTicker(activitiesCleanerInterval)
	go func() {
		for {
			select {
			case <-i.cleanerTicker.C:
				i.CleanupActivitiesOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("project activities cleaner started")
}

// stopActivitiesCleaner halts the cleaner goroutine.
func (i *Instance) stopActivitiesCleaner(_ context.Context) {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}

// CleanupActivitiesOnce reads the configured retention setting, derives
// the cutoff and deletes older rows. Errors are logged and swallowed so
// the loop keeps running. Exported so tests can drive a single sweep
// without the ticker.
func (i *Instance) CleanupActivitiesOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, activitiesCleanerBatchTimeout)
	defer cancel()

	days, err := i.settings.GetUint16(ctx, settingsCategory, settingsActivitiesRetentionDays)
	if err != nil {
		i.logger.Error("failed to read activities retention setting", zap.Error(err))
		return
	}
	if days == 0 {
		// Defensive: the setting validator forbids 0, but if a
		// migration ever changes that, treat 0 as "no retention" so
		// the sweep doesn't drop every row.
		return
	}

	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)

	n, err := i.deleteActivitiesOlderThan(ctx, cutoff)
	if err != nil {
		i.logger.Error("failed to clean old project activities", zap.Error(err))
		return
	}
	if n > 0 {
		i.logger.Info("cleaned old project activities",
			zap.Int64("count", n),
			zap.Time("cutoff", cutoff),
		)
	}
}

// deleteActivitiesOlderThan removes rows with `created_at < t` and
// returns the count. Internal — exposed only via the cleaner.
func (i *Instance) deleteActivitiesOlderThan(ctx context.Context, t time.Time) (int64, error) {
	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository()).
		DeleteProjectActivitiesBefore(ctx, t)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete old project activities")
		return 0, db.Error(err)
	}
	return n, nil
}
