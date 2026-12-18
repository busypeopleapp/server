package storage_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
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

	t.Run("database error", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectExec("-- name: DeleteStorage").
			WithArgs(testStorageID).
			WillReturnError(assert.AnError)

		err := i.Delete(t.Context(), testStorageID)
		require.ErrorIs(t, err, db.ErrDB)
	})
}
