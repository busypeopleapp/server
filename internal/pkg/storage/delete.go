package storage

import (
	"context"
	"errors"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// ErrStorageInUse is returned when deleting a storage that workspaces, deleted
// ones not purged yet included, or files are still on.
var ErrStorageInUse = errors.New("storage is in use")

// Delete deletes a storage by its identifier, or fails with ErrStorageInUse
// when workspaces or files are on it. The in-memory driver list is
// refreshed afterwards so callers stop seeing the removed driver.
func (i *Instance) Delete(ctx context.Context, id types.IDV7) error {
	if err := i.db.Write().GetRepository().DeleteStorage(ctx, id); err != nil {
		if db.IsForeignKeyViolation(err) {
			return ErrStorageInUse
		}
		i.logger.Warn("failed to delete storage", zap.Error(err))
		return db.Error(err)
	}
	return i.refreshList(ctx)
}
