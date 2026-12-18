package storage

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// ListParamsOrder defines the ordering options for listing storages.
type ListParamsOrder string

// Ordering options for listing storages.
const (
	OrderUpdated ListParamsOrder = "updated" // Order by last update date (default)
	OrderName    ListParamsOrder = "name"    // Order by name
)

// ListParams represents the parameters to list storages.
type ListParams struct {
	Name      *string                 // Partial match on storage name.
	Type      *repository.StorageType // Restrict to a single storage type.
	Order     ListParamsOrder
	OrderDesc bool

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// List returns a paginated list of storages matching the given parameters.
func (i *Instance) List(ctx context.Context, params ListParams) ([]*Storage, int64, error) {
	dbParams := &repository.SelectStoragesParams{
		Limit:  params.Limit,
		Offset: params.Offset,
	}

	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.Type != nil {
		dbParams.Type = repository.NullStorageType{StorageType: *params.Type, Valid: true}
	}
	if params.Order != "" && params.Order != OrderUpdated {
		dbParams.Order = db.FromString(string(params.Order))
	}
	if params.OrderDesc {
		dbParams.Desc = db.FromBool(true)
	}

	rows, err := i.db.Read().GetRepository().SelectStorages(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list storages")
		return nil, 0, db.Error(err)
	}

	total := int64(0)
	res := make([]*Storage, len(rows))
	for j, row := range rows {
		res[j] = FromDB(&repository.Storage{
			ID:        row.ID,
			IsDefault: row.IsDefault,
			Type:      row.Type,
			Name:      row.Name,
			Settings:  row.Settings,
			UsedBytes: row.UsedBytes,
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		})
		total = row.FullCount
	}

	return res, total, nil
}

func (i *Instance) refreshList(ctx context.Context) error {
	rows, err := i.db.Read().GetRepository().SelectAllStorages(ctx)
	if err != nil {
		i.logger.Warn("failed to get storages", zap.Error(err))
		return db.Error(err)
	}

	list := make(map[types.IDV7]storer.Driver)
	for _, row := range rows {
		drv, errNew := storer.New(ctx, row)
		if errNew != nil {
			i.logger.Warn(
				"failed to create storage driver",
				zap.Error(errNew),
				zap.Stringer("id", row.ID),
				zap.String("name", row.Name),
				zap.String("type", string(row.Type)),
			)
			continue
		}
		list[row.ID] = storer.Instrument(drv, string(row.Type))
	}
	i.storagesMtx.Lock()
	i.storages = list
	i.storagesMtx.Unlock()
	return nil
}
