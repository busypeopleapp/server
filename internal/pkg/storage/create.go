package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

var (
	// ErrNameAlreadyUsed is returned when trying to use a name for a storage that is already used.
	ErrNameAlreadyUsed = errors.New("storage name is already used")
	// ErrNameInvalid is returned when trying to use an invalid name for a storage.
	ErrNameInvalid = errors.New("storage name is invalid")
)

// CreateLocal creates a new local filesystem storage.
func (i *Instance) CreateLocal(ctx context.Context, name string, settings storer.LocalSettings) (*Storage, error) {
	set, err := json.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return i.create(ctx, name, repository.StorageTypeLocal, set)
}

// CreateS3 creates a new S3 storage.
func (i *Instance) CreateS3(ctx context.Context, name string, settings storer.S3Settings) (*Storage, error) {
	set, err := json.Marshal(settings) //nolint:gosec // G117: credentials are stored on purpose.
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return i.create(ctx, name, repository.StorageTypeS3, set)
}

// CreateAzureBlob creates a new Azure Blob Storage storage.
func (i *Instance) CreateAzureBlob(
	ctx context.Context,
	name string,
	settings storer.AzureBlobSettings,
) (*Storage, error) {
	set, err := json.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}
	return i.create(ctx, name, repository.StorageTypeAzblob, set)
}

// create inserts a storage. The first one becomes the default, and goes to
// the workspaces waiting for a storage in the same transaction.
func (i *Instance) create(
	ctx context.Context,
	name string,
	typ repository.StorageType,
	settings []byte,
) (*Storage, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 {
		return nil, ErrNameInvalid
	}
	if err := i.ValidateSettings(ctx, typ, settings); err != nil {
		return nil, err
	}

	tx, _, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &tx, i.logger)

	row, err := i.db.Write().GetRepository().WithTx(tx).InsertStorage(ctx, &repository.InsertStorageParams{
		Name:     name,
		Type:     typ,
		Settings: settings,
	})
	if db.IsUniqueViolation(err) {
		return nil, ErrNameAlreadyUsed
	}
	if err != nil {
		i.logger.Warn("failed to insert storage", zap.Error(err))
		return nil, db.Error(err)
	}
	forget := func(context.Context) {}
	if row.IsDefault {
		if forget, err = i.workspaces.AssignDefaultStorage(ctx, tx); err != nil {
			return nil, fmt.Errorf("failed to assign the storage to workspaces: %w", err)
		}
	}
	if err = db.CommitIfOwned(ctx, &tx); err != nil {
		return nil, err
	}
	forget(ctx)

	if refreshErr := i.refreshList(ctx); refreshErr != nil {
		return nil, refreshErr
	}
	return FromDB(row), nil
}
