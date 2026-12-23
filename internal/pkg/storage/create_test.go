package storage_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_CreateLocal(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBStorage()
		row.Name = "primary"
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertStorage").
			WithArgs(repository.StorageTypeLocal, "primary", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(row)...)).
			Times(1)
		m.write.ExpectCommit()
		expectRefreshList(m)

		got, err := i.CreateLocal(t.Context(), "primary", storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, "primary", got.Name())
		assert.Equal(t, repository.StorageTypeLocal, got.Type())
	})

	t.Run("the first one goes to the workspaces waiting for a storage", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBStorage()
		row.IsDefault = true
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertStorage").
			WithArgs(repository.StorageTypeLocal, "primary", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(row)...))
		dropped := expectAssignDefault(m)
		m.write.ExpectCommit()
		expectRefreshList(m)

		_, err := i.CreateLocal(t.Context(), "primary", storer.LocalSettings{RootPath: t.TempDir()})
		require.NoError(t, err)
		assert.True(t, dropped())
	})

	t.Run("nothing is created when it cannot go to them", func(t *testing.T) {
		i, m := getInstance(t)

		row := testDBStorage()
		row.IsDefault = true
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertStorage").
			WithArgs(repository.StorageTypeLocal, "primary", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(row)...))
		m.workspaces.On("AssignDefaultStorage", mock.Anything, mock.Anything).Return(nil, assert.AnError).Once()
		m.write.ExpectRollback()

		_, err := i.CreateLocal(t.Context(), "primary", storer.LocalSettings{RootPath: t.TempDir()})
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("trims surrounding whitespace from name", func(t *testing.T) {
		// The create path must trim before persisting so an admin who pastes
		// "  primary  " ends up with the same row as "primary".
		i, m := getInstance(t)

		row := testDBStorage()
		row.Name = "primary"
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertStorage").
			WithArgs(repository.StorageTypeLocal, "primary", pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(row)...)).
			Times(1)
		m.write.ExpectCommit()
		expectRefreshList(m)

		got, err := i.CreateLocal(t.Context(), "  primary  ", storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.NoError(t, err)
		assert.Equal(t, "primary", got.Name())
	})

	t.Run("empty name is rejected", func(t *testing.T) {
		// No DB call should be made — the mocks fail the test if a query
		// runs without a matching expectation.
		i, _ := getInstance(t)

		got, err := i.CreateLocal(t.Context(), "", storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("whitespace-only name is rejected", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.CreateLocal(t.Context(), "   \t  ", storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("name longer than 128 chars is rejected", func(t *testing.T) {
		i, _ := getInstance(t)

		long := make([]byte, 129)
		for j := range long {
			long[j] = 'a'
		}

		got, err := i.CreateLocal(t.Context(), string(long), storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("name validation runs before driver settings check", func(t *testing.T) {
		// Both name and settings are bad; the error must be ErrNameInvalid,
		// not the driver-level "root_path is required". This locks in the
		// ordering so future refactors don't accidentally leak driver-level
		// errors when the input was structurally bad to begin with.
		i, _ := getInstance(t)

		got, err := i.CreateLocal(t.Context(), "", storer.LocalSettings{})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("invalid driver settings", func(t *testing.T) {
		// RootPath is required for local storage; an empty value must fail
		// validation BEFORE any DB write happens.
		i, _ := getInstance(t)

		got, err := i.CreateLocal(t.Context(), "broken", storer.LocalSettings{})
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Contains(t, err.Error(), "invalid configuration")
	})

	t.Run("name conflict bubbles ErrNameAlreadyUsed", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertStorage").
			WithArgs(repository.StorageTypeLocal, "taken", pgxmock.AnyArg()).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		got, err := i.CreateLocal(t.Context(), "taken", storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.ErrorIs(t, err, storage.ErrNameAlreadyUsed)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertStorage").
			WithArgs(repository.StorageTypeLocal, "boom", pgxmock.AnyArg()).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		got, err := i.CreateLocal(t.Context(), "boom", storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}

func Test_Instance_CreateS3(t *testing.T) {
	t.Run("invalid driver settings (no bucket)", func(t *testing.T) {
		// The S3 driver needs a real reachable endpoint to pass its startup
		// probe, so the cleanly-isolated (no DB at all) check we can run is
		// the settings-validation path: missing bucket must short-circuit
		// before any DB call.
		i, _ := getInstance(t)

		got, err := i.CreateS3(t.Context(), "no-bucket", storer.S3Settings{})
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Contains(t, err.Error(), "invalid configuration")
	})

	t.Run("empty name is rejected before any driver work", func(t *testing.T) {
		i, _ := getInstance(t)

		got, err := i.CreateS3(t.Context(), "  ", storer.S3Settings{})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})
}
