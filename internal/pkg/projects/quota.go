package projects

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// ErrQuota is returned when an operation would exceed the workspace's
// project quota (i.e. a Create would push the workspace past
// quota.Projects()).
var ErrQuota = errors.New("project quota reached")

// CountInWorkspace is the number of projects of a workspace, as its plan's
// projects quota counts them.
func (i *Instance) CountInWorkspace(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error) {
	count, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		CountProjectsInWorkspace(ctx, workspace)
	if err != nil {
		i.logger.Warn(
			"failed to count projects in workspace",
			zap.String("workspace_id", workspace.String()),
			zap.Error(err),
		)
		return 0, fmt.Errorf("failed to count projects in workspace: %w", err)
	}
	return count, nil
}

// checkProjectsQuota verifies that creating one more project in the given
// workspace would not exceed the workspace's quota. Returns nil when:
//   - the workspace has no plan;
//   - its plan has been deleted (treated as "no limit");
//   - its plan has no Projects() limit;
//   - the count of projects in the workspace is below the limit.
//
// Returns [ErrQuota] when the workspace is at or above its project limit.
func (i *Instance) checkProjectsQuota(
	ctx context.Context,
	workspace types.IDV7,
	tx ...pgx.Tx,
) error {
	w, err := i.workspaces.Get(ctx, workspace, tx...)
	if err != nil {
		return err
	}

	planID := w.Plan()
	if !planID.Valid {
		return nil
	}

	q, err := i.plans.Get(ctx, planID.IDV7, tx...)
	if err != nil {
		// A dangling plan assignment (plan deleted) is treated
		// as "no limit" rather than blocking project creations.
		if errors.Is(err, plans.ErrNoSuchPlan) {
			return nil
		}
		return err
	}
	limit := q.Projects()
	if limit == nil {
		return nil
	}

	count, err := i.CountInWorkspace(ctx, workspace, tx...)
	if err != nil {
		return err
	}
	if count >= int64(*limit) {
		return ErrQuota
	}
	return nil
}
