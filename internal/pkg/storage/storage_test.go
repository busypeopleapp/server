package storage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func Test_FromDB(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	id := types.NewIDV7Random()

	data := &repository.Storage{
		ID:        id,
		IsDefault: true,
		Type:      repository.StorageTypeS3,
		Name:      "primary",
		Settings:  []byte(`{"bucket":"b"}`),
		UsedBytes: 4096,
		CreatedAt: now,
		UpdatedAt: now.Add(time.Hour),
	}

	s := storage.FromDB(data)

	assert.Equal(t, id, s.ID())
	assert.True(t, s.IsDefault())
	assert.Equal(t, repository.StorageTypeS3, s.Type())
	assert.Equal(t, "primary", s.Name())
	assert.JSONEq(t, `{"bucket":"b"}`, string(s.Settings()))
	assert.Equal(t, int64(4096), s.UsedBytes())
	assert.Equal(t, now, s.CreatedAt())
	assert.Equal(t, now.Add(time.Hour), s.UpdatedAt())
}

func Test_FromDB_ZeroValues(t *testing.T) {
	s := storage.FromDB(&repository.Storage{Name: "blank"})

	assert.Equal(t, "blank", s.Name())
	assert.False(t, s.IsDefault())
	assert.Equal(t, int64(0), s.UsedBytes())
	assert.Empty(t, s.Settings())
}
