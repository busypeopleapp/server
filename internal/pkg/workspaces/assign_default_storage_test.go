package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_AssignDefaultStorage(t *testing.T) {
	t.Run("publishes and logs each, then drops their caches", func(t *testing.T) {
		i, m := getInstance(t)
		ids := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
		rows := m.write.NewRows([]string{"id", "slug"})
		m.write.ExpectBegin()
		for _, id := range ids {
			rows.AddRow(id, "slug-"+id.String())
			expectBrokerWorkspaceUpdated(t, m, id)
			expectAdminLogWorkspaceUpdated(t, m, id, nil)
		}
		m.write.ExpectQuery("-- name: AssignDefaultStorage").WillReturnRows(rows)

		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		forget, err := i.AssignDefaultStorage(t.Context(), tx)
		require.NoError(t, err)

		// Only once the caller committed.
		m.store.AssertNotCalled(t, "Delete")
		for _, id := range ids {
			m.store.On("Delete", t.Context(), "workspace:id:"+id.String()).Return().Once()
			m.store.On("Delete", t.Context(), "workspace:slug:slug-"+id.String()).Return().Once()
		}
		forget(t.Context())
	})

	t.Run("db error", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: AssignDefaultStorage").WillReturnError(assert.AnError)

		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		_, err = i.AssignDefaultStorage(t.Context(), tx)
		require.ErrorIs(t, err, db.ErrDB)
	})
}

// noStorageMigration tells the workspaces without a storage on purpose.
const noStorageMigration = "20261223172247_add_no_storage_to_workspaces.sql"

func Test_AssignDefaultStorage_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, noStorageMigration)
	ctx := t.Context()
	q := repository.New(tx)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	storageOf := func(id types.IDV7) (storage types.NullIDV7) { //nolint:nonamedreturns // scanned.
		t.Helper()
		require.NoError(t, tx.QueryRow(ctx, `SELECT storage FROM workspaces WHERE id = $1`, id).Scan(&storage))
		return storage
	}
	create := func(noStorage bool) types.IDV7 {
		t.Helper()
		w, err := q.InsertWorkspace(ctx, &repository.InsertWorkspaceParams{
			Name: "W", Slug: types.NewIDV7Random().String(), NoStorage: noStorage,
		})
		require.NoError(t, err)
		require.False(t, w.Storage.Valid)
		assert.Equal(t, noStorage, w.NoStorage)
		return w.ID
	}
	// No storage yet, nor workspaces waiting for one.
	exec(`UPDATE storages SET is_default = FALSE`)
	exec(`UPDATE workspaces SET no_storage = TRUE WHERE storage IS NULL`)
	waiting, trashed, onPurpose := create(false), create(false), create(true)
	exec(`UPDATE workspaces SET deleted_at = NOW() WHERE id = $1`, trashed)

	assigned, err := q.AssignDefaultStorage(ctx)
	require.NoError(t, err)
	assert.Empty(t, assigned, "no default storage")

	id := types.NewIDV7Random()
	storage := types.NewNullIDV7FromIDV7(&id)
	exec(`INSERT INTO storages (id, name, type, is_default) VALUES ($1, $2, 'local', TRUE)`, id, id.String())
	assigned, err = q.AssignDefaultStorage(ctx)
	require.NoError(t, err)
	assert.Len(t, assigned, 2)
	assert.Equal(t, storage, storageOf(waiting))
	assert.Equal(t, storage, storageOf(trashed), "it can be restored")
	assert.False(t, storageOf(onPurpose).Valid)

	assigned, err = q.AssignDefaultStorage(ctx)
	require.NoError(t, err)
	assert.Empty(t, assigned)

	// An admin can still give one to a workspace without any.
	n, err := q.SetWorkspaceStorage(ctx, &repository.SetWorkspaceStorageParams{ID: onPurpose, Storage: storage})
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	assert.Equal(t, storage, storageOf(onPurpose))
}

func Test_NoStorageMigration_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	testhelpers.RunMigrationDown(t, tx, noStorageMigration)
	exec(`DELETE FROM goose_db_version WHERE version_id = 20261223172247`)

	def, other := types.NewIDV7Random(), types.NewIDV7Random()
	exec(`UPDATE storages SET is_default = FALSE`)
	for id, isDefault := range map[types.IDV7]bool{def: true, other: false} {
		exec(
			`INSERT INTO storages (id, name, type, is_default) VALUES ($1, $2, 'local', $3)`,
			id,
			id.String(),
			isDefault,
		)
	}
	without, with := types.NewIDV7Random(), types.NewIDV7Random()
	exec(`INSERT INTO workspaces (id, name, slug) VALUES ($1, 'Without', $2)`, without, without.String())
	exec(`INSERT INTO workspaces (id, name, slug, storage) VALUES ($1, 'With', $2, $3)`, with, with.String(), other)

	require.True(t, testhelpers.RunMigration(t, tx, noStorageMigration))
	for id, want := range map[types.IDV7]types.IDV7{without: def, with: other} {
		var got types.IDV7
		var noStorage bool
		require.NoError(t, tx.QueryRow(ctx, `SELECT storage, no_storage FROM workspaces WHERE id = $1`, id).
			Scan(&got, &noStorage))
		assert.Equal(t, want, got)
		assert.False(t, noStorage)
	}
}
