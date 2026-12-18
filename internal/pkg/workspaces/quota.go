package workspaces

import (
	"context"
	"errors"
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

var (
	// ErrQuota is returned when an operation would exceed a workspace quota
	// (e.g. adding a member when the workspace is at its user limit).
	ErrQuota = errors.New("workspace quota reached")
)

// MembersCount is the number of active members of a workspace, as its
// plan's users quota counts them.
func (i *Instance) MembersCount(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error) {
	count, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		CountActiveWorkspaceMembers(ctx, workspace)
	if err != nil {
		i.logger.Warn(
			"failed to count active workspace members",
			zap.String("workspace_id", workspace.String()),
			zap.Error(err),
		)
		return 0, fmt.Errorf("failed to count active workspace members: %w", err)
	}
	return count, nil
}

// checkUserQuota verifies that adding one more user to the workspace would
// not exceed the quota's user limit. Returns nil when:
//   - the workspace has no plan;
//   - its plan has no user limit (Users() is nil);
//   - the count is below the limit.
//
// Returns ErrQuota when the workspace is at or above its user limit. The
// caller passes an already-loaded Workspace so we do not re-fetch it from
// cache/DB; idempotent re-adds (existing active members) must be filtered
// upstream — they are not charged against the quota.
func (i *Instance) checkUserQuota(
	ctx context.Context,
	w Workspace,
	tx ...pgx.Tx,
) error {
	planID := w.Plan()
	if !planID.Valid {
		return nil
	}

	q, err := i.plans.Get(ctx, planID.IDV7, tx...)
	if err != nil {
		// A dangling plan assignment (plan deleted) is treated
		// as "no limit" rather than blocking member additions.
		if errors.Is(err, plans.ErrNoSuchPlan) {
			return nil
		}
		return err
	}
	limit := q.Users()
	if limit == nil {
		return nil
	}

	count, err := i.MembersCount(ctx, w.ID(), tx...)
	if err != nil {
		return err
	}
	if count >= int64(*limit) {
		return ErrQuota
	}
	return nil
}

// setWorkspacePlan upserts the plan assigned to a workspace.
func (i *Instance) setWorkspacePlan(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	quota types.NullIDV7,
) error {
	if err := q.UpsertWorkspacePlan(ctx, &repository.UpsertWorkspacePlanParams{
		Workspace: workspace,
		Plan:      quota,
	}); err != nil {
		i.logger.Warn("failed to update the workspace plan", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// changeWorkspacePlan assigns another plan, or none, to a workspace and
// publishes what the plan allowed before and allows now, so settings it
// turns off are reported. Assigning the same plan changes nothing.
func (i *Instance) changeWorkspacePlan(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	workspace types.IDV7,
	plan types.NullIDV7,
) error {
	var previous types.NullIDV7
	row, err := q.SelectWorkspacePlan(ctx, workspace)
	switch {
	case err == nil:
		previous = row.Plan
	case !db.IsErrNotFound(err):
		i.logger.Warn("failed to read the workspace plan", zap.Error(err))
		return db.Error(err)
	}
	if previous.Valid == plan.Valid && (!plan.Valid || previous.IDV7.Equal(plan.IDV7)) {
		return nil
	}
	before, err := i.entitlementsOf(ctx, previous, tx)
	if err != nil {
		return err
	}
	after, err := i.entitlementsOf(ctx, plan, tx)
	if err != nil {
		return err
	}
	if err = i.setWorkspacePlan(ctx, q, workspace, plan); err != nil {
		return err
	}
	if _, err = i.broker.Publish(ctx, broker.ChannelNormal, messages.NewWorkspacePlanChanged(
		workspace, before.Snapshot(), after.Snapshot(),
	), broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish the workspace plan change: %w", err)
	}
	return nil
}

// entitlementsOf is what a plan allows; everything for none, or one that
// no longer exists.
func (i *Instance) entitlementsOf(ctx context.Context, plan types.NullIDV7, tx pgx.Tx) (plans.Entitlements, error) {
	if !plan.Valid {
		return plans.NewEntitlements(nil), nil
	}
	p, err := i.plans.Get(ctx, plan.IDV7, tx)
	if errors.Is(err, plans.ErrNoSuchPlan) {
		return plans.NewEntitlements(nil), nil
	}
	if err != nil {
		return plans.Entitlements{}, fmt.Errorf("failed to read a plan: %w", err)
	}
	return plans.NewEntitlements(p), nil
}
