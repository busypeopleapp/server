package documents

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
)

// startBlocksCleaner runs the orphan-blocks sweep on a ticker until
// `runningCtx` is cancelled. Mirrors `startActivitiesCleaner` in the
// projects package — same shape, same lifecycle contract.
func (i *Instance) startBlocksCleaner() {
	i.cleanerTicker = time.NewTicker(blocksCleanerInterval)
	go func() {
		for {
			select {
			case <-i.cleanerTicker.C:
				i.CleanupBlocksOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("document blocks cleaner started")
}

// stopBlocksCleaner halts the cleaner goroutine. Idempotent — safe to
// call when the ticker was never started (e.g. failed `OnStart`).
func (i *Instance) stopBlocksCleaner(_ context.Context) {
	if i.cleanerTicker != nil {
		i.cleanerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}

// CleanupBlocksOnce sweeps every `documents_blocks` row that has no
// matching `documents_versions_blocks.block_id` join row AND was
// created more than [blocksCleanerGracePeriod] ago. Errors are logged
// and swallowed so the loop keeps running. Exported so tests can drive
// a single sweep without the ticker.
func (i *Instance) CleanupBlocksOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, blocksCleanerBatchTimeout)
	defer cancel()

	cutoff := time.Now().Add(-blocksCleanerGracePeriod)

	n, err := repository.QWithOptionalTX(i.db.Write().GetRepository()).
		DeleteOrphanedDocumentBlocks(ctx, cutoff)
	if err != nil {
		i.logger.With(zap.Error(err)).Error("failed to clean orphaned document blocks")
		return
	}
	if n > 0 {
		i.logger.Info("cleaned orphaned document blocks",
			zap.Int64("count", n),
			zap.Time("cutoff", cutoff),
		)
	}
}
