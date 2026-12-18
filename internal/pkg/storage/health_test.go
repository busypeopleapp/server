package storage_test

import (
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/storage"
)

// liveStorage is a local storage in a temporary directory.
func liveStorage(t *testing.T, isDefault bool) *repository.Storage {
	t.Helper()
	row := testDBStorage()
	row.IsDefault = isDefault
	row.Settings = []byte(`{"root_path":"` + t.TempDir() + `"}`)
	return row
}

// loadDrivers builds the drivers of the rows, through a mutation's refresh.
func loadDrivers(t *testing.T, i *storage.Instance, m *mocks, rows ...*repository.Storage) {
	t.Helper()
	m.write.ExpectExec("-- name: DeleteStorage").
		WithArgs(testStorageID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectAllStorages(m, rows...)
	require.NoError(t, i.Delete(t.Context(), testStorageID))
}

func expectAllStorages(m *mocks, rows ...*repository.Storage) {
	result := pgxmock.NewRows(storageColumns)
	for _, row := range rows {
		result.AddRow(storageRowValues(row)...)
	}
	m.read.ExpectQuery("-- name: SelectAllStorages").WillReturnRows(result)
}

// cacheTTL is the health setting's default.
const cacheTTL = 30 * time.Second

func Test_Instance_CheckHealth(t *testing.T) {
	t.Run("every storage answers", func(t *testing.T) {
		i, m := getInstance(t)
		row := liveStorage(t, true)
		loadDrivers(t, i, m, row)
		expectAllStorages(m, row)

		res := i.CheckHealth(t.Context(), cacheTTL)

		assert.Equal(t, health.StatusGreen, res.Status)
		assert.Contains(t, res.Details["storages"], "primary")
	})

	t.Run("cached", func(t *testing.T) {
		i, m := getInstance(t)
		row := liveStorage(t, true)
		loadDrivers(t, i, m, row)
		expectAllStorages(m, row)

		first := i.CheckHealth(t.Context(), cacheTTL)
		second := i.CheckHealth(t.Context(), cacheTTL)

		assert.Equal(t, first, second)
	})

	t.Run("a storage without driver", func(t *testing.T) {
		i, m := getInstance(t)
		expectAllStorages(m, liveStorage(t, true))

		res := i.CheckHealth(t.Context(), cacheTTL)

		assert.Equal(t, health.StatusYellow, res.Status)
		assert.Equal(t, "some storages do not answer: their files are unreachable", res.Message)
	})

	t.Run("no default storage", func(t *testing.T) {
		i, m := getInstance(t)
		row := liveStorage(t, false)
		loadDrivers(t, i, m, row)
		expectAllStorages(m, row)

		res := i.CheckHealth(t.Context(), cacheTTL)

		assert.Equal(t, health.StatusYellow, res.Status)
		assert.Equal(t, "no storage is the default: uploads fail", res.Message)
	})

	t.Run("no storage", func(t *testing.T) {
		i, m := getInstance(t)
		expectAllStorages(m)

		res := i.CheckHealth(t.Context(), cacheTTL)

		assert.Equal(t, health.StatusYellow, res.Status)
		assert.Equal(t, "no storage is configured: uploads fail", res.Message)
	})

	t.Run("storages cannot be listed", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectAllStorages").WillReturnError(assert.AnError)

		res := i.CheckHealth(t.Context(), cacheTTL)

		assert.Equal(t, health.StatusYellow, res.Status)
	})
}
