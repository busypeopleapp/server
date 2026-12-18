package files

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
)

// startPendingCleaner runs the abandoned-upload sweep on a ticker until
// `runningCtx` is cancelled. Mirrors `startBlocksCleaner` in the
// documents package — same shape, same lifecycle contract.
func (i *Instance) startPendingCleaner() {
	i.cleanerTicker = time.NewTicker(pendingCleanerInterval)
	go func() {
		for {
			select {
			case <-i.cleanerTicker.C:
				i.CleanupPendingOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("abandoned uploads cleaner started")
}

// stopPendingCleaner halts the cleaner goroutine. Idempotent — safe to
// call when the ticker was never started (e.g. failed `OnStart`).
func (i *Instance) stopPendingCleaner(_ context.Context) {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}

// CleanupPendingOnce sweeps `files` rows that never reached `ready` and
// are older than [pendingCleanerGracePeriod], dropping whatever partial
// object each left in its storage.
//
// These rows still count against their workspace's quota — that is the
// point of counting them — so the sweep is what gives reserved-but-unused
// bytes back. A pending row never credited `storages.used_bytes`, so
// nothing is debited here.
//
// Errors are logged and swallowed so the loop keeps running. Exported so
// tests can drive a single sweep without the ticker.
func (i *Instance) CleanupPendingOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, pendingCleanerBatchTimeout)
	defer cancel()

	cutoff := time.Now().Add(-pendingCleanerGracePeriod)

	rows, err := i.db.Read().GetRepository().SelectStalePendingFiles(ctx, &repository.SelectStalePendingFilesParams{
		CreatedAt: cutoff,
		Limit:     pendingCleanerBatchSize,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Error("failed to list abandoned uploads")
		return
	}
	if len(rows) == 0 {
		return
	}

	cleaned := 0
	for _, row := range rows {
		if i.cleanupPendingRow(ctx, FromDB(row)) {
			cleaned++
		}
	}
	i.logger.Info("cleaned abandoned uploads",
		zap.Int("count", cleaned),
		zap.Time("cutoff", cutoff),
	)
}

// cleanupPendingRow drops one abandoned upload, reporting whether the row
// went away.
//
// The object is removed first: a row deleted while its bytes survive is
// unreclaimable, whereas an object deleted while the row survives is
// retried on the next sweep. storer.Delete is idempotent, so an upload
// that never wrote anything costs one no-op call.
func (i *Instance) cleanupPendingRow(ctx context.Context, f *File) bool {
	if drv, err := i.storage.Driver(f.Storage()); err == nil {
		if err = drv.Delete(ctx, f.Path()); err != nil {
			i.logger.Warn("failed to delete abandoned object",
				zap.String("file_id", f.ID().String()),
				zap.String("path", f.Path()),
				zap.Error(err),
			)
			return false
		}
	}

	if err := i.db.Write().GetRepository().DeleteFile(ctx, f.ID()); err != nil {
		i.logger.Warn("failed to delete abandoned upload row",
			zap.String("file_id", f.ID().String()),
			zap.Error(err),
		)
		return false
	}
	return true
}
