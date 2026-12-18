package db_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
)

func TestNewDB(t *testing.T) {
	d := db.NewDB(nil, nil)
	assert.NotNil(t, d)
	assert.NotNil(t, d.Read())
	assert.NotNil(t, d.Write())
}

func TestDB_ReadWrite(t *testing.T) {
	d := db.NewDB(nil, nil)

	// nil conn creates a connDriver with nil Querier
	assert.Nil(t, d.Read().GetConn())
	assert.NotNil(t, d.Read().GetRepository())
	assert.Nil(t, d.Write().GetConn())
	assert.NotNil(t, d.Write().GetRepository())
}

func TestDB_SetDrivers(t *testing.T) {
	d := db.NewDB(nil, nil)

	readBefore := d.Read()
	writeBefore := d.Write()

	d.SetDrivers(nil, nil)

	readAfter := d.Read()
	writeAfter := d.Write()

	// SetDrivers creates new drivers, so pointers should differ
	assert.NotSame(t, readBefore, readAfter)
	assert.NotSame(t, writeBefore, writeAfter)
}

func TestError(t *testing.T) {
	t.Run("a failure is the database error", func(t *testing.T) {
		err := db.Error(errors.New("connection refused"))
		assert.Same(t, db.ErrDB, err)
	})

	t.Run("a canceled context is the database error, and canceled", func(t *testing.T) {
		err := db.Error(fmt.Errorf("query: %w", context.Canceled))
		require.ErrorIs(t, err, db.ErrDB)
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, db.ErrDB.Error(), err.Error())
	})

	t.Run("an exceeded deadline is only the database error", func(t *testing.T) {
		err := db.Error(context.DeadlineExceeded)
		assert.Same(t, db.ErrDB, err)
	})
}

func TestIsErrNotFound(t *testing.T) {
	assert.True(t, db.IsErrNotFound(pgx.ErrNoRows))
	assert.True(t, db.IsErrNotFound(db.ErrNoRows))
	assert.False(t, db.IsErrNotFound(errors.New("other")))
	assert.False(t, db.IsErrNotFound(nil))
}

func TestIsErrTxClosed(t *testing.T) {
	assert.True(t, db.IsErrTxClosed(pgx.ErrTxClosed))
	assert.False(t, db.IsErrTxClosed(errors.New("other")))
	assert.False(t, db.IsErrTxClosed(nil))
}

func TestIsUniqueViolation(t *testing.T) {
	t.Run("nil error", func(t *testing.T) {
		assert.False(t, db.IsUniqueViolation(nil))
	})

	t.Run("unique violation", func(t *testing.T) {
		err := &pgconn.PgError{Code: pgerrcode.UniqueViolation}
		assert.True(t, db.IsUniqueViolation(err))
	})

	t.Run("other pg error", func(t *testing.T) {
		err := &pgconn.PgError{Code: pgerrcode.ForeignKeyViolation}
		assert.False(t, db.IsUniqueViolation(err))
	})

	t.Run("non-pg error", func(t *testing.T) {
		assert.False(t, db.IsUniqueViolation(errors.New("something")))
	})
}

func TestIsUniqueViolationOn(t *testing.T) {
	err := &pgconn.PgError{Code: pgerrcode.UniqueViolation, ConstraintName: "things_slug_unique"}
	assert.True(t, db.IsUniqueViolationOn(err, "things_slug_unique"))
	assert.True(t, db.IsUniqueViolationOn(fmt.Errorf("wrapped: %w", err), "things_slug_unique"))
	assert.False(t, db.IsUniqueViolationOn(err, "things_name_unique"))
	assert.False(
		t,
		db.IsUniqueViolationOn(
			&pgconn.PgError{Code: pgerrcode.ForeignKeyViolation, ConstraintName: "things_slug_unique"},
			"things_slug_unique",
		),
	)
	assert.False(t, db.IsUniqueViolationOn(nil, "things_slug_unique"))
	assert.False(t, db.IsUniqueViolationOn(errors.New("something"), "things_slug_unique"))
}
