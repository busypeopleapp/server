package storage

import (
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Storage represents a configured storage backend (its DB row, not the Driver).
type Storage struct {
	data *repository.Storage
}

// FromDB creates a Storage from a *repository.Storage row.
func FromDB(data *repository.Storage) *Storage {
	return &Storage{data: data}
}

// CreatedAt returns when the storage was created.
func (s *Storage) CreatedAt() time.Time { return s.data.CreatedAt }

// ID returns the identifier of the storage.
func (s *Storage) ID() types.IDV7 { return s.data.ID }

// IsDefault reports whether the storage is the instance default.
func (s *Storage) IsDefault() bool { return s.data.IsDefault }

// Name returns the display name of the storage.
func (s *Storage) Name() string { return s.data.Name }

// Settings returns the raw JSON-encoded driver settings.
func (s *Storage) Settings() []byte { return s.data.Settings }

// Type returns the driver type of the storage.
func (s *Storage) Type() repository.StorageType { return s.data.Type }

// UpdatedAt returns when the storage was last updated.
func (s *Storage) UpdatedAt() time.Time { return s.data.UpdatedAt }

// UsedBytes returns the cumulative bytes accounted for in the storage.
func (s *Storage) UsedBytes() int64 { return s.data.UsedBytes }
