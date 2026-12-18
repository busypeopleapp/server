package storage

import (
	"context"
	"errors"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// ErrNoDefaultStorage is returned when the instance has no storage flagged
// as the default — i.e. no storage has ever been created.
var ErrNoDefaultStorage = errors.New("no default storage")

// ErrStorageUnavailable is returned when a storage row exists but has no
// live driver. Drivers are built on startup and on every mutation by
// refreshList; one whose construction failed (bad credentials, unreachable
// mount, ...) is logged and skipped, leaving the row in place but unserved.
// Callers should treat this as a temporary, operator-fixable condition
// rather than a missing storage.
var ErrStorageUnavailable = errors.New("storage driver is unavailable")

// DefaultDriver returns the instance-default storage and its live driver.
//
// Returns [ErrNoDefaultStorage] when no storage has been configured yet and
// [ErrStorageUnavailable] when the default row's driver failed to come up.
func (i *Instance) DefaultDriver(ctx context.Context) (types.IDV7, storer.Driver, error) {
	row, err := i.db.Read().GetRepository().SelectDefaultStorage(ctx)
	if err != nil {
		if db.IsErrNotFound(err) {
			return types.IDV7{}, nil, ErrNoDefaultStorage
		}
		i.logger.Warn("failed to get default storage", zap.Error(err))
		return types.IDV7{}, nil, db.Error(err)
	}

	drv, err := i.Driver(row.ID)
	if err != nil {
		return types.IDV7{}, nil, err
	}
	return row.ID, drv, nil
}

// Driver returns the live driver for the given storage identifier.
//
// Lookup is in-memory: the map is populated by refreshList on startup and
// rebuilt on every Create / Update / Delete. An identifier that is absent
// is either unknown or belongs to a row whose driver failed to build, so
// the two cases are distinguished by a follow-up row read.
func (i *Instance) Driver(id types.IDV7) (storer.Driver, error) {
	i.storagesMtx.RLock()
	drv, ok := i.storages[id]
	i.storagesMtx.RUnlock()
	if ok {
		return drv, nil
	}
	return nil, ErrStorageUnavailable
}
