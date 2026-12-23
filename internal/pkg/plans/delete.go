package plans

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrPlanInUse is returned when deleting a plan that workspaces have.
var ErrPlanInUse = errors.New("plan assigned to workspaces")

// Delete deletes a plan by its identifier; [ErrPlanInUse] while workspaces
// have it, deleted ones not purged yet included. The workspaces package
// deletes one with them (`DeletePlan`). In a caller's transaction, call
// [Instance.Forget] once it is committed.
func (i *Instance) Delete(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error {
	queries := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	err := queries.DeletePlan(ctx, id)
	if db.IsForeignKeyViolation(err) {
		return ErrPlanInUse
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete plan")
		return db.Error(err)
	}
	if len(tx) == 0 {
		i.Forget(ctx, id)
	}
	return nil
}

// Forget drops the cached plan.
func (i *Instance) Forget(ctx context.Context, id types.IDV7) {
	i.cache.Delete(ctx, planCacheKey(id))
}
