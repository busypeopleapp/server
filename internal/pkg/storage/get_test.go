package storage_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

var (
	testStorageID, _ = types.NewIDV7("a1ceab08-1e2d-7d47-a563-e68c1d685b28")

	storageColumns = []string{
		"id", "is_default", "type", "name", "settings", "used_bytes",
		"created_at", "updated_at",
	}
)

func testDBStorage() *repository.Storage {
	return &repository.Storage{
		ID:        testStorageID,
		IsDefault: false,
		Type:      repository.StorageTypeLocal,
		Name:      "primary",
		Settings:  []byte(`{"root_path":"/tmp/store"}`),
		UsedBytes: 0,
		CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func storageRowValues(s *repository.Storage) []any {
	return []any{
		s.ID, s.IsDefault, s.Type, s.Name, s.Settings, s.UsedBytes,
		s.CreatedAt, s.UpdatedAt,
	}
}

func Test_Instance_Get(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBStorage()
		m.read.ExpectQuery("-- name: SelectStorageByID").
			WithArgs(testStorageID).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(row)...)).
			Times(1)

		got, err := i.Get(t.Context(), testStorageID)
		require.NoError(t, err)
		assert.Equal(t, testStorageID, got.ID())
		assert.Equal(t, "primary", got.Name())
		assert.Equal(t, repository.StorageTypeLocal, got.Type())
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStorageByID").
			WithArgs(testStorageID).
			WillReturnError(db.ErrNoRows)

		got, err := i.Get(t.Context(), testStorageID)
		require.ErrorIs(t, err, storage.ErrNoSuchStorage)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStorageByID").
			WithArgs(testStorageID).
			WillReturnError(assert.AnError)

		got, err := i.Get(t.Context(), testStorageID)
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}
