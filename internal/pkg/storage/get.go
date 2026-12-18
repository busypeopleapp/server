package storage

import (
	"context"
	"errors"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// ErrNoSuchStorage is returned when a requested storage does not exist.
var ErrNoSuchStorage = errors.New("no such storage")

// Get retrieves a storage by its identifier.
func (i *Instance) Get(ctx context.Context, id types.IDV7) (*Storage, error) {
	row, err := i.db.Read().GetRepository().SelectStorageByID(ctx, id)
	if err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchStorage
		}
		i.logger.Warn("failed to get storage by id", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}
	return FromDB(row), nil
}
