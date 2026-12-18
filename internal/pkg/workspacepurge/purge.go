package workspacepurge

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// purgeJob names the lock of the purge, so one server purges at a
	// time.
	purgeJob = "workspaces.purge"
	// purgeBatch is how many workspaces one run purges at most: each can
	// hold a lot, the next run takes the rest.
	purgeBatch = 10
)

// PurgeOnce deletes for good the workspaces deleted more than
// [workspaces.SettingsPurgeDays] before `now`, which cannot be restored any
// more: first their files, with the bytes behind them and the storage
// counter, then their row, which takes everything else with it (foreign
// keys cascade). Each workspace is purged
// on its own, so one failing is logged and left to the next run without
// holding back the others. Runs on one server at a time; returns how many
// workspaces it purged. Exported so tests can drive a run without the
// ticker.
func (i *Instance) PurgeOnce(ctx context.Context, now time.Time) (int, error) {
	purged := 0
	_, err := db.RunExclusive(ctx, i.db, purgeJob, func(ctx context.Context, tx pgx.Tx) error {
		before, err := i.workspaces.PurgeBefore(ctx, now)
		if err != nil {
			return err
		}
		ids, err := i.db.Write().GetRepository().WithTx(tx).SelectWorkspacesToPurge(ctx,
			&repository.SelectWorkspacesToPurgeParams{Before: before, MaxCount: purgeBatch})
		if err != nil {
			i.logger.Warn("failed to list the workspaces to purge", zap.Error(err))
			return db.Error(err)
		}
		for _, id := range ids {
			if i.purge(ctx, id, before) {
				purged++
			}
		}
		return nil
	})
	return purged, err
}

// purge deletes one deleted workspace for good, reporting whether it did.
// Its row is deleted outside the job's transaction (which only holds the
// lock), so a workspace purged stays purged whatever comes next.
func (i *Instance) purge(ctx context.Context, id types.IDV7, before time.Time) bool {
	logger := i.logger.With(zap.String("workspace", id.String()))
	n, err := i.files.DeleteWorkspaceFiles(ctx, id)
	if err != nil {
		logger.Warn("failed to delete the files of a deleted workspace", zap.Int("deleted", n), zap.Error(err))
		return false
	}
	rows, err := i.db.Write().GetRepository().PurgeWorkspace(ctx, &repository.PurgeWorkspaceParams{
		ID: id, Before: before,
	})
	if err != nil {
		logger.Warn("failed to purge a deleted workspace", zap.Error(err))
		return false
	}
	if rows == 0 {
		// Restored (or purged by another run) since it was listed.
		return false
	}
	logger.Info("purged a deleted workspace", zap.Int("files", n))
	return true
}

// start runs the purge every [purgeInterval] until the module stops.
func (i *Instance) start() {
	i.ticker = time.NewTicker(purgeInterval)
	go func() {
		for {
			select {
			case <-i.ticker.C:
				i.runOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("deleted workspaces purge started")
}

// runOnce runs one purge, logging its outcome.
func (i *Instance) runOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, purgeTimeout)
	defer cancel()
	n, err := i.PurgeOnce(ctx, time.Now())
	if err != nil {
		i.logger.Warn("deleted workspaces purge failed", zap.Error(err))
		return
	}
	if n > 0 {
		i.logger.Info("purged deleted workspaces", zap.Int("count", n))
	}
}

// stop halts the purge. Safe when it never started.
func (i *Instance) stop() {
	if i.ticker != nil {
		i.ticker.Stop()
	}
	i.runningCtxCancel(errStopping)
}
