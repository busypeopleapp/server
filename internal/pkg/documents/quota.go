package documents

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

// ErrQuota is returned when a create would push a workspace past its
// document quota. Internal documents don't trigger this check — only
// user-facing documents count.
var ErrQuota = errors.New("document quota reached")

// CountInWorkspace is the number of user-facing documents of a workspace,
// as its plan's documents quota counts them (internal ones left out).
func (i *Instance) CountInWorkspace(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error) {
	count, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		CountWorkspaceDocuments(ctx, workspace)
	if err != nil {
		i.logger.Warn(
			"failed to count documents in workspace",
			zap.String("workspace_id", workspace.String()),
			zap.Error(err),
		)
		return 0, fmt.Errorf("failed to count documents in workspace: %w", err)
	}
	return count, nil
}

// checkDocumentsQuota verifies that creating one more (user-facing)
// page in the workspace would not exceed the
// workspace's `Documents` quota. Internal documents are excluded —
// they back system content (task descriptions, comments, ...) and aren't
// subject to the limit. Mirrors `projects.checkProjectsQuota`:
//
//   - Workspace has no plan        → no limit.
//   - Assigned quota was deleted             → no limit (defensive).
//   - Assigned quota has no Documents limit  → no limit.
//   - User-facing-doc count >= limit         → returns [ErrQuota].
func (i *Instance) checkDocumentsQuota(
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
		// Dangling quota assignment (referenced quota deleted) is
		// treated as "no limit" rather than blocking work.
		if errors.Is(err, plans.ErrNoSuchPlan) {
			return nil
		}
		return err
	}
	limit := q.Documents()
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
