package exports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

const (
	// cleanupJob names the lock of the cleanup, so one server deletes at a
	// time.
	cleanupJob = "workspaces.exports.cleanup"
	// cleanupBatch is how many exports one cleanup deletes at most.
	cleanupBatch = 100
)

// CleanupOnce deletes the archives past their expiry, object and row, and
// the failed exports older than [Lifetime]. An archive whose storage is
// unavailable is left to the next run; one whose storage was deleted goes
// with its row only. Runs on one server at a time; returns how many it
// deleted. Exported so tests can drive a run without the ticker.
func (i *Instance) CleanupOnce(ctx context.Context) (int, error) {
	deleted := 0
	_, err := db.RunExclusive(ctx, i.db, cleanupJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository()
		rows, err := q.WithTx(tx).SelectExpiredWorkspaceExports(ctx, &repository.SelectExpiredWorkspaceExportsParams{
			FailedBefore: time.Now().Add(-Lifetime), MaxRows: cleanupBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list the expired exports", zap.Error(err))
			return db.Error(err)
		}
		for _, row := range rows {
			e := FromDB(row)
			if e.storage.Valid && e.path != "" {
				drv, errDriver := i.storage.Driver(e.storage.IDV7)
				if errDriver != nil {
					i.logger.Warn(
						"export storage is unavailable",
						zap.String("export", e.ID.String()),
						zap.Error(errDriver),
					)
					continue
				}
				if err = drv.Delete(ctx, e.path); err != nil {
					i.logger.Warn("failed to delete an archive", zap.String("export", e.ID.String()), zap.Error(err))
					continue
				}
			}
			if err = q.DeleteWorkspaceExport(ctx, e.ID); err != nil {
				i.logger.Warn("failed to delete an export", zap.String("export", e.ID.String()), zap.Error(err))
				continue
			}
			ExportsDeletedTotal.Inc()
			deleted++
		}
		return nil
	})
	return deleted, err
}
