package changes

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// CleanOnce deletes the changes a later one repeats, then those past the
// retention, on one server instance at a time. Errors are logged: the next
// run does the work again. Exported so tests run it without the ticker.
func (i *Instance) CleanOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, cleanTimeout)
	defer cancel()
	days, err := i.settings.GetUint16(ctx, settingsCategory, settingsRetentionDays)
	if err != nil {
		i.logger.Warn("failed to read the live changes retention", zap.Error(err))
		return
	}
	var compacted, expired int64
	if _, err = db.RunExclusive(ctx, i.db, lockName, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		now := time.Now()
		var errClean error
		if compacted, errClean = q.CompactRealtimeChanges(ctx, now.Add(-compactWindow)); errClean != nil {
			return errClean
		}
		if days == 0 {
			return nil // the setting forbids it; never delete everything
		}
		expired, errClean = q.DeleteExpiredRealtimeChanges(ctx, &repository.DeleteExpiredRealtimeChangesParams{
			Before: now.Add(-time.Duration(days) * 24 * time.Hour), Max: expireBatch,
		})
		return errClean
	}); err != nil {
		i.logger.Warn("failed to clean the live changes", zap.Error(err))
		return
	}
	ChangesCompactedTotal.Add(float64(compacted))
	ChangesExpiredTotal.Add(float64(expired))
	if compacted > 0 || expired > 0 {
		i.logger.Debug("cleaned the live changes", zap.Int64("compacted", compacted), zap.Int64("expired", expired))
	}
}

// start cleans every [cleanInterval] until the module stops.
func (i *Instance) start() {
	ticker := time.NewTicker(cleanInterval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				i.CleanOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
}
