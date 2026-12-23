package workspaces

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// DeletePlan deletes a plan, taking it off the workspaces that have it, as
// [Instance.Update] with RemovePlan does: they are left with every feature
// and no limit. All in one transaction; nothing when there is no such plan.
// `admin` is recorded on the workspaces' admin log entries.
func (i *Instance) DeletePlan(ctx context.Context, plan types.IDV7, admin *types.IDV7) error {
	tx, _, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &tx, i.logger)
	q := i.db.Write().GetRepository().WithTx(tx)

	if _, err = q.LockPlan(ctx, plan); err != nil {
		if db.IsErrNotFound(err) {
			return nil
		}
		i.logger.Warn("failed to lock a plan to delete", zap.Error(err))
		return db.Error(err)
	}
	taken, err := i.takePlanOff(ctx, q, tx, plan, admin)
	if err != nil {
		return err
	}
	if err = i.plans.Delete(ctx, plan, tx); err != nil {
		return fmt.Errorf("failed to delete the plan: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &tx); err != nil {
		return err
	}

	for _, w := range taken {
		i.cache.Delete(ctx, getWorkspaceIDCacheKey(w.ID))
		i.cache.Delete(ctx, getWorkspaceSlugCacheKey(w.Slug))
		i.plans.ForgetWorkspace(ctx, w.ID)
	}
	i.plans.Forget(ctx, plan)
	return nil
}

// takePlanOff leaves the workspaces that have a plan without any,
// publishing and logging it for each; it returns them.
func (i *Instance) takePlanOff(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	plan types.IDV7,
	admin *types.IDV7,
) ([]*repository.TakePlanOffWorkspacesRow, error) {
	before, err := i.entitlementsOf(ctx, types.NewNullIDV7FromIDV7(&plan), tx)
	if err != nil {
		return nil, err
	}
	taken, err := q.TakePlanOffWorkspaces(ctx, plan)
	if err != nil {
		i.logger.Warn("failed to take a plan off its workspaces", zap.Error(err))
		return nil, db.Error(err)
	}
	after := plans.NewEntitlements(nil)
	for _, w := range taken {
		if _, err = i.broker.Publish(ctx, broker.ChannelNormal, messages.NewWorkspacePlanChanged(
			w.ID, before.Snapshot(), after.Snapshot(),
		), broker.WithTX(tx)); err != nil {
			return nil, fmt.Errorf("failed to publish the workspace plan change: %w", err)
		}
		if err = i.publishWorkspaceUpdated(ctx, tx, w.ID); err != nil {
			return nil, err
		}
		if err = i.logWorkspaceAction(ctx, tx, w.ID, repository.AdminLogActionUpdate, admin); err != nil {
			return nil, err
		}
	}
	return taken, nil
}
