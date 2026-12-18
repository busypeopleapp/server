package storage_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_Update(t *testing.T) {
	t.Run("name only happy path", func(t *testing.T) {
		i, m := getInstance(t)

		updated := testDBStorage()
		updated.Name = "renamed"

		m.write.ExpectQuery("-- name: UpdateStorage").
			WithArgs(testStorageID, db.FromString("renamed"), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(updated)...)).
			Times(1)
		expectRefreshList(m)

		newName := "renamed"
		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &newName,
		})
		require.NoError(t, err)
		assert.Equal(t, "renamed", got.Name())
	})

	t.Run("trims surrounding whitespace from name before persisting", func(t *testing.T) {
		i, m := getInstance(t)

		updated := testDBStorage()
		updated.Name = "renamed"

		m.write.ExpectQuery("-- name: UpdateStorage").
			WithArgs(testStorageID, db.FromString("renamed"), pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(updated)...)).
			Times(1)
		expectRefreshList(m)

		padded := "  renamed  "
		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &padded,
		})
		require.NoError(t, err)
		assert.Equal(t, "renamed", got.Name())
	})

	t.Run("empty name is rejected before any DB work", func(t *testing.T) {
		i, _ := getInstance(t)

		empty := ""
		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &empty,
		})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("whitespace-only name is rejected", func(t *testing.T) {
		i, _ := getInstance(t)

		ws := "   "
		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &ws,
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
		s := string(long)
		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &s,
		})
		require.ErrorIs(t, err, storage.ErrNameInvalid)
		assert.Nil(t, got)
	})

	t.Run("settings re-validation hits driver before DB", func(t *testing.T) {
		// Settings are validated against the existing storage type. We hand
		// it a row of type=local and ship malformed JSON for the new
		// settings: the driver's parser must reject it before the UPDATE
		// query is even attempted.
		i, m := getInstance(t)

		current := testDBStorage()
		m.read.ExpectQuery("-- name: SelectStorageByID").
			WithArgs(testStorageID).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(current)...)).
			Times(1)

		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Settings: []byte("{not json"),
		})
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Contains(t, err.Error(), "invalid configuration")
	})

	t.Run("settings re-validation success", func(t *testing.T) {
		i, m := getInstance(t)

		current := testDBStorage()
		current.Type = repository.StorageTypeLocal
		newSettings := []byte(`{"root_path":"` + t.TempDir() + `"}`)

		m.read.ExpectQuery("-- name: SelectStorageByID").
			WithArgs(testStorageID).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(current)...)).
			Times(1)

		updated := testDBStorage()
		updated.Settings = newSettings
		m.write.ExpectQuery("-- name: UpdateStorage").
			WithArgs(testStorageID, pgxmock.AnyArg(), newSettings).
			WillReturnRows(pgxmock.NewRows(storageColumns).AddRow(storageRowValues(updated)...)).
			Times(1)
		expectRefreshList(m)

		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Settings: newSettings,
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.JSONEq(t, string(newSettings), string(got.Settings()))
	})

	t.Run("not found on settings pre-fetch", func(t *testing.T) {
		i, m := getInstance(t)

		m.read.ExpectQuery("-- name: SelectStorageByID").
			WithArgs(testStorageID).
			WillReturnError(db.ErrNoRows)

		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Settings: []byte(`{"root_path":"/x"}`),
		})
		require.ErrorIs(t, err, storage.ErrNoSuchStorage)
		assert.Nil(t, got)
	})

	t.Run("not found on update", func(t *testing.T) {
		i, m := getInstance(t)

		newName := "renamed"
		m.write.ExpectQuery("-- name: UpdateStorage").
			WithArgs(testStorageID, db.FromString(newName), pgxmock.AnyArg()).
			WillReturnError(db.ErrNoRows)

		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &newName,
		})
		require.ErrorIs(t, err, storage.ErrNoSuchStorage)
		assert.Nil(t, got)
	})

	t.Run("name conflict", func(t *testing.T) {
		i, m := getInstance(t)

		newName := "taken"
		m.write.ExpectQuery("-- name: UpdateStorage").
			WithArgs(testStorageID, db.FromString(newName), pgxmock.AnyArg()).
			WillReturnError(testhelpers.ViolationErr())

		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &newName,
		})
		require.ErrorIs(t, err, storage.ErrNameAlreadyUsed)
		assert.Nil(t, got)
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		newName := "boom"
		m.write.ExpectQuery("-- name: UpdateStorage").
			WithArgs(testStorageID, db.FromString(newName), pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		got, err := i.Update(t.Context(), testStorageID, storage.UpdateParams{
			Name: &newName,
		})
		require.ErrorIs(t, err, db.ErrDB)
		assert.Nil(t, got)
	})
}
