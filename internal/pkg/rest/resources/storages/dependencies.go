package storages

import (
	"context"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// Storage is the subset of the storage handler used by the storages resource.
type Storage interface {
	CreateLocal(ctx context.Context, name string, settings storer.LocalSettings) (*storage.Storage, error)
	CreateS3(ctx context.Context, name string, settings storer.S3Settings) (*storage.Storage, error)
	CreateAzureBlob(ctx context.Context, name string, settings storer.AzureBlobSettings) (*storage.Storage, error)
	Delete(ctx context.Context, id types.IDV7) error
	Get(ctx context.Context, id types.IDV7) (*storage.Storage, error)
	List(ctx context.Context, params storage.ListParams) ([]*storage.Storage, int64, error)
	SetDefault(ctx context.Context, id types.IDV7) error
	Update(ctx context.Context, id types.IDV7, params storage.UpdateParams) (*storage.Storage, error)
	ValidateSettings(ctx context.Context, typ repository.StorageType, settings any) error
}
