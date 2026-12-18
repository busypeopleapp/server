package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// ErrQuota is returned when storing a file would push a workspace past
// its storage quota.
var ErrQuota = errors.New("storage quota reached")

// StorageUsed is the storage a workspace uses against its plan's storage
// quota, in bytes: its files, pending ones at their declared size.
func (i *Instance) StorageUsed(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error) {
	used, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SumWorkspaceFileBytes(ctx, workspace)
	if err != nil {
		i.logger.Warn(
			"failed to sum file bytes in workspace",
			zap.String("workspace_id", workspace.String()),
			zap.Error(err),
		)
		return 0, fmt.Errorf("failed to sum file bytes in workspace: %w", err)
	}
	return used, nil
}

// checkStorageQuota verifies that reserving `incoming` more bytes in the
// workspace would not exceed its `Storage` quota.
//
// The workspace is passed in rather than re-read: every caller already
// holds it, and fetching it again would double the reads on the hot path.
// Mirrors
// `documents.checkDocumentsQuota`:
//
//   - Workspace has no plan    → no limit.
//   - Assigned quota was deleted         → no limit (defensive).
//   - Assigned quota has no Storage limit → no limit.
//   - Accounted bytes + incoming > limit → returns [ErrQuota].
//
// The accounted total counts pending rows at their declared size, so a
// burst of concurrent registrations cannot collectively overshoot the
// limit while every individual check still sees headroom. Bytes reserved
// by an upload that never lands are returned by the cleaner.
func (i *Instance) checkStorageQuota(
	ctx context.Context,
	w workspaces.Workspace,
	incoming int64,
) error {
	planID := w.Plan()
	if !planID.Valid {
		return nil
	}

	q, err := i.plans.Get(ctx, planID.IDV7)
	if err != nil {
		// Dangling quota assignment (referenced quota deleted) is
		// treated as "no limit" rather than blocking work.
		if errors.Is(err, plans.ErrNoSuchPlan) {
			return nil
		}
		return err
	}
	limit := q.Storage()
	if limit == nil {
		return nil
	}

	used, err := i.StorageUsed(ctx, w.ID())
	if err != nil {
		return err
	}
	if used+incoming > *limit {
		return ErrQuota
	}
	return nil
}
