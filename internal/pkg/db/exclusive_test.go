package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/testhelpers"
)

func TestRunExclusive(t *testing.T) {
	const name = "test.job"
	lockQuery := "SELECT pg_try_advisory_xact_lock"

	t.Run("runs and commits when the lock is free", func(t *testing.T) {
		h, _, write := testhelpers.GetTestDB(t)
		write.ExpectBegin()
		write.ExpectQuery(lockQuery).WithArgs(name).
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		write.ExpectCommit()

		called := false
		ran, err := db.RunExclusive(t.Context(), h, name, func(_ context.Context, tx pgx.Tx) error {
			called = true
			assert.NotNil(t, tx)
			return nil
		})
		require.NoError(t, err)
		assert.True(t, ran)
		assert.True(t, called)
	})

	t.Run("skips when another instance holds the lock", func(t *testing.T) {
		h, _, write := testhelpers.GetTestDB(t)
		write.ExpectBegin()
		write.ExpectQuery(lockQuery).WithArgs(name).
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(false))
		write.ExpectRollback()

		ran, err := db.RunExclusive(t.Context(), h, name, func(context.Context, pgx.Tx) error {
			t.Fatal("must not run")
			return nil
		})
		require.NoError(t, err)
		assert.False(t, ran)
	})

	t.Run("rolls back when the job fails", func(t *testing.T) {
		h, _, write := testhelpers.GetTestDB(t)
		write.ExpectBegin()
		write.ExpectQuery(lockQuery).WithArgs(name).
			WillReturnRows(pgxmock.NewRows([]string{"locked"}).AddRow(true))
		write.ExpectRollback()

		ran, err := db.RunExclusive(t.Context(), h, name, func(context.Context, pgx.Tx) error {
			return assert.AnError
		})
		require.ErrorIs(t, err, assert.AnError)
		assert.True(t, ran)
	})

	t.Run("a lock error rolls back", func(t *testing.T) {
		h, _, write := testhelpers.GetTestDB(t)
		write.ExpectBegin()
		write.ExpectQuery(lockQuery).WithArgs(name).WillReturnError(assert.AnError)
		write.ExpectRollback()

		ran, err := db.RunExclusive(t.Context(), h, name, func(context.Context, pgx.Tx) error { return nil })
		require.ErrorIs(t, err, assert.AnError)
		assert.False(t, ran)
	})

	t.Run("a begin error is returned", func(t *testing.T) {
		h, _, write := testhelpers.GetTestDB(t)
		write.ExpectBegin().WillReturnError(assert.AnError)

		ran, err := db.RunExclusive(t.Context(), h, name, func(context.Context, pgx.Tx) error { return nil })
		require.ErrorIs(t, err, assert.AnError)
		assert.False(t, ran)
	})
}
