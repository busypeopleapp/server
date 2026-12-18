package domains

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// CheckOnce checks again the verified domains last checked more than
// [CheckInterval] ago: a domain whose record is gone is suspended, a
// suspended one found again is resumed, and a domain suspended for
// [SuspensionGrace] goes back to pending. A failed lookup changes nothing.
// Errors are logged. Exported so tests can drive a pass without the ticker.
func (i *Instance) CheckOnce(ctx context.Context) {
	now := time.Now()
	q := i.db.Write().GetRepository()
	for {
		rows, err := q.ClaimWorkspaceDomainsToCheck(ctx, &repository.ClaimWorkspaceDomainsToCheckParams{
			Before:   db.FromTime(now.Add(-CheckInterval)),
			MaxCount: checkBatch,
		})
		if err != nil {
			i.logger.Error("failed to take the domains to check", zap.Error(err))
			return
		}
		for _, row := range rows {
			i.check(ctx, row)
		}
		if len(rows) < checkBatch || ctx.Err() != nil {
			break
		}
	}
	released, err := q.ReleaseWorkspaceDomains(ctx, db.FromTime(now.Add(-SuspensionGrace)))
	if err != nil {
		i.logger.Error("failed to release the domains suspended for too long", zap.Error(err))
		return
	}
	for _, row := range released {
		i.log(ctx, nil, repository.AdminLogActionUpdate, row, string(StatusPending))
	}
}

const (
	// checkerInterval is how often the checker looks for domains to check.
	checkerInterval = time.Hour
	// checkerTimeout bounds a pass of the checker.
	checkerTimeout = 50 * time.Minute
	// checkBatch is how many domains a server takes at once.
	checkBatch = 100
)

// check checks one verified domain again.
func (i *Instance) check(ctx context.Context, row *repository.WorkspaceDomain) {
	found, err := i.lookup(ctx, row)
	q := i.db.Write().GetRepository()
	switch {
	case err != nil:
		ChecksTotal.Inc("error")
		i.logger.Info("failed to check a domain", zap.String("domain", row.Domain), zap.Error(err))
	case found:
		ChecksTotal.Inc("found")
		n, errResume := q.ResumeWorkspaceDomain(ctx, row.ID)
		if errResume != nil {
			i.logger.Error("failed to resume a domain", zap.String("domain", row.Domain), zap.Error(errResume))
		} else if n > 0 {
			i.log(ctx, nil, repository.AdminLogActionUpdate, row, string(StatusVerified))
		}
	default:
		ChecksTotal.Inc("missing")
		n, errSuspend := q.SuspendWorkspaceDomain(ctx, row.ID)
		if errSuspend != nil {
			i.logger.Error("failed to suspend a domain", zap.String("domain", row.Domain), zap.Error(errSuspend))
		} else if n > 0 {
			i.log(ctx, nil, repository.AdminLogActionUpdate, row, string(StatusSuspended))
		}
	}
}

// startChecker runs CheckOnce at start, then every [checkerInterval],
// until the module stops.
func (i *Instance) startChecker() {
	i.checkerTicker = time.NewTicker(checkerInterval)
	go func() {
		for {
			ctx, cancel := context.WithTimeout(i.runningCtx, checkerTimeout)
			i.CheckOnce(ctx)
			cancel()
			select {
			case <-i.checkerTicker.C:
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
}

// stopChecker halts the checker.
func (i *Instance) stopChecker() {
	if i.checkerTicker != nil {
		i.checkerTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}
