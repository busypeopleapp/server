package plans

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Delete deletes a plan by its identifier.
func (i *Instance) Delete(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error {
	queries := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if err := queries.DeletePlan(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete plan")
		return db.Error(err)
	}

	i.cache.Delete(ctx, planCacheKey(id))

	return nil
}
