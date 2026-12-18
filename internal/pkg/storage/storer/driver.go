// Package storer holds the file-storage backend abstraction (Driver) and
// its concrete implementations (Local, S3, AzureBlob).
package storer

import (
	"context"
	"fmt"
	"io"

	"busypeople.tech/server/internal/pkg/db/repository"
)

// Driver is the file-storage backend abstraction. Concrete implementations
// (local filesystem, object storage, ...) are wired in by the fx provider.
type Driver interface {
	// Delete removes the file at the given path. Returns no error when the
	// path does not exist (delete is idempotent).
	Delete(ctx context.Context, path string) error
	// Exists reports whether a file is stored at the given path.
	Exists(ctx context.Context, path string) (bool, error)
	// Get opens the file at the given path for reading. The caller is
	// responsible for closing the returned reader.
	Get(ctx context.Context, path string) (io.ReadCloser, error)
	// Put creates a file.
	Put(ctx context.Context, path string, content io.Reader) error
}

// DriverConfig is the drivers configuration passed to driver at setup (NewXX).
// Settings is a JSON-encoded blob whose shape is driver-specific; each
// constructor unmarshals it into its own typed settings struct.
type DriverConfig struct {
	Type     repository.StorageType
	Settings []byte
}

// New dispatches on the storage row's Type to build the matching [Driver].
// The row's Settings JSONB column is forwarded verbatim as the bytes for
// the concrete constructor ([NewLocal], [NewS3], ...) to decode. An unknown
// Type produces a descriptive error so an operator can spot a stale enum
// or missing driver wiring at boot rather than at the first I/O call.
//
// Errors from the dispatched constructor are wrapped with the storage
// name so log lines and admin-UI messages stay correlatable to the row
// without the caller having to plumb extra context.
func New(ctx context.Context, row *repository.Storage) (Driver, error) {
	cfg := DriverConfig{Type: row.Type, Settings: row.Settings}

	var (
		d   Driver
		err error
	)
	switch row.Type {
	case repository.StorageTypeLocal:
		d, err = NewLocal(ctx, cfg)
	case repository.StorageTypeS3:
		d, err = NewS3(ctx, cfg)
	case repository.StorageTypeAzblob:
		d, err = NewAzureBlob(ctx, cfg)
	default:
		return nil, fmt.Errorf("unknown storage type %q for storage %q", row.Type, row.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("storage %q: %w", row.Name, err)
	}
	return d, nil
}
