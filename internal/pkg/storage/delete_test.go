package storage_test

import (
	"testing"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// expectRefreshList stubs the SelectAllStorages query that runs after every
// mutation so the in-memory driver map is rebuilt. Returns no rows by default
// — individual tests that care about the rebuilt drivers should call the
// dedicated mock setup themselves.
func expectRefreshList(m *mocks) {
	m.read.ExpectQuery("-- name: SelectAllStorages").
		WillReturnRows(pgxmock.NewRows(storageColumns)).
		Times(1)
}

func Test_Instance_Delete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectExec("-- name: DeleteStorage").
			WithArgs(testStorageID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1)).
			Times(1)
		expectRefreshList(m)

		err := i.Delete(t.Context(), testStorageID)
		require.NoError(t, err)
	})

	t.Run("storage in use", func(t *testing.T) {
		for _, code := range []string{pgerrcode.RestrictViolation, pgerrcode.ForeignKeyViolation} {
			i, m := getInstance(t)

			m.write.ExpectExec("-- name: DeleteStorage").
				WithArgs(testStorageID).
				WillReturnError(&pgconn.PgError{Code: code})

			require.ErrorIs(t, i.Delete(t.Context(), testStorageID), storage.ErrStorageInUse)
		}
	})

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectExec("-- name: DeleteStorage").
			WithArgs(testStorageID).
			WillReturnError(assert.AnError)

		err := i.Delete(t.Context(), testStorageID)
		require.ErrorIs(t, err, db.ErrDB)
	})
}

func Test_Delete_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	q := repository.New(tx)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	newStorage := func() types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		exec(`INSERT INTO storages (id, "type", name) VALUES ($1, 'local', $2)`, id, id.String())
		return id
	}
	newWorkspace := func(storage *types.IDV7) types.IDV7 {
		t.Helper()
		id := types.NewIDV7Random()
		exec(`INSERT INTO workspaces (id, name, slug, storage) VALUES ($1, 'Stored', $2, $3)`, id, id.String(), storage)
		return id
	}
	ofWorkspace, ofTrashed, ofFile, unused := newStorage(), newStorage(), newStorage(), newStorage()
	newWorkspace(&ofWorkspace)
	exec(`UPDATE workspaces SET deleted_at = NOW() WHERE id = $1`, newWorkspace(&ofTrashed))
	file := types.NewIDV7Random()
	exec(
		`INSERT INTO files (id, workspace, storage, name, mime_type, "path") VALUES ($1, $2, $3, 'f', 'text/plain', $4)`,
		file,
		newWorkspace(nil),
		ofFile,
		file.String(),
	)

	for name, id := range map[string]types.IDV7{
		"workspace": ofWorkspace, "deleted workspace": ofTrashed, "file": ofFile,
	} {
		exec(`SAVEPOINT refused`)
		assert.True(t, db.IsForeignKeyViolation(q.DeleteStorage(t.Context(), id)), name)
		exec(`ROLLBACK TO SAVEPOINT refused`)
	}
	require.NoError(t, q.DeleteStorage(t.Context(), unused))
}
