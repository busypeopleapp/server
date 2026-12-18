package storage_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/storage"
)

func Test_Instance_SetDefault(t *testing.T) {
	t.Run("happy path swaps default in single tx", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: ClearDefaultStorage").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)
		m.write.ExpectExec("-- name: SetDefaultStorage").
			WithArgs(testStorageID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)
		m.write.ExpectCommit()
		expectRefreshList(m)

		err := i.SetDefault(t.Context(), testStorageID)
		require.NoError(t, err)
	})

	t.Run("not found rolls the transaction back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: ClearDefaultStorage").
			WillReturnResult(pgxmock.NewResult("UPDATE", 0)).
			Times(1)
		m.write.ExpectExec("-- name: SetDefaultStorage").
			WithArgs(testStorageID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0)).
			Times(1)
		m.write.ExpectRollback()

		err := i.SetDefault(t.Context(), testStorageID)
		require.ErrorIs(t, err, storage.ErrNoSuchStorage)
	})

	t.Run("clear failure rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: ClearDefaultStorage").
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.SetDefault(t.Context(), testStorageID)
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("set failure rolls back", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: ClearDefaultStorage").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1)).
			Times(1)
		m.write.ExpectExec("-- name: SetDefaultStorage").
			WithArgs(testStorageID).
			WillReturnError(assert.AnError)
		m.write.ExpectRollback()

		err := i.SetDefault(t.Context(), testStorageID)
		require.ErrorIs(t, err, db.ErrDB)
	})

	t.Run("begin failure", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin().WillReturnError(assert.AnError)

		err := i.SetDefault(t.Context(), testStorageID)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "begin transaction")
	})
}
