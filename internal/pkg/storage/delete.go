package storage

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// Delete deletes a storage by its identifier. The in-memory driver list is
// refreshed afterwards so callers stop seeing the removed driver.
func (i *Instance) Delete(ctx context.Context, id types.IDV7) error {
	if err := i.db.Write().GetRepository().DeleteStorage(ctx, id); err != nil {
		i.logger.Warn("failed to delete storage", zap.Error(err))
		return db.Error(err)
	}
	return i.refreshList(ctx)
}
