package storage

import (
	"context"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// UpdateParams represents the parameters to update a storage.
// Nil fields are not changed. Settings, when provided, must be a JSON-encoded
// payload matching the existing storage type — the type itself is immutable.
type UpdateParams struct {
	Name     *string // Storage display name.
	Settings []byte  // Driver settings as raw JSON bytes (nil = no change).
}

// Update partially updates a storage. When Settings is provided it is
// validated against the storage's existing type before being persisted; on
// success, the in-memory driver list is refreshed so subsequent reads pick
// up the new configuration.
func (i *Instance) Update(ctx context.Context, id types.IDV7, params UpdateParams) (*Storage, error) {
	if params.Name != nil {
		trimmed := strings.TrimSpace(*params.Name)
		if trimmed == "" || len(trimmed) > 128 {
			return nil, ErrNameInvalid
		}
		params.Name = &trimmed
	}

	if params.Settings != nil {
		current, err := i.db.Read().GetRepository().SelectStorageByID(ctx, id)
		if err != nil {
			if db.IsErrNotFound(err) {
				return nil, ErrNoSuchStorage
			}
			i.logger.Warn("failed to get storage for update", zap.Error(err))
			return nil, db.Error(err)
		}
		if validateErr := i.ValidateSettings(ctx, current.Type, params.Settings); validateErr != nil {
			return nil, validateErr
		}
	}

	dbParams := &repository.UpdateStorageParams{
		ID:       id,
		Settings: params.Settings,
	}
	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}

	updated, err := i.db.Write().GetRepository().UpdateStorage(ctx, dbParams)
	if err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchStorage
		}
		if db.IsUniqueViolation(err) {
			return nil, ErrNameAlreadyUsed
		}
		i.logger.With(zap.Error(err)).Warn("failed to update storage")
		return nil, db.Error(err)
	}

	if refreshErr := i.refreshList(ctx); refreshErr != nil {
		return nil, refreshErr
	}
	return FromDB(updated), nil
}
