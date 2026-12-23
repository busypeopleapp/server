// Package db holds database operations.
package db

import (
	"context"
	"errors"
	"sync"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
)

var (
	// ErrNoRows is returned when no rows are found.
	ErrNoRows = pgx.ErrNoRows
	// ErrDB is the general database error.
	ErrDB = errors.New("database error")
)

// Querier is the interface for database operations.
type Querier interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, arguments ...any) (commandTag pgconn.CommandTag, err error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Driver is the interface for database operations.
type Driver interface {
	GetConn() Querier
	GetRepository() repository.TXQuerier
}

// Handler is the interface for the db module.
type Handler interface {
	Read() Driver
	Write() Driver
}

// DB is the database handler.
type DB struct {
	read      Driver
	write     Driver
	driverMtx sync.RWMutex

	// Set by New and only used by the module's lifecycle hooks; a DB built
	// with NewDB (tests, seeding) leaves them zeroed.
	config    Config
	logger    *zap.Logger
	readConn  *pgxpool.Pool
	writeConn *pgxpool.Pool
}

// NewDB creates a new DB with the given read and write queriers.
func NewDB(read, write Querier) *DB {
	return &DB{
		read:      newConnDriver(read),
		write:     newConnDriver(write),
		driverMtx: sync.RWMutex{},
	}
}

func (d *DB) Read() Driver {
	d.driverMtx.RLock()
	defer d.driverMtx.RUnlock()
	return d.read
}

func (d *DB) Write() Driver {
	d.driverMtx.RLock()
	defer d.driverMtx.RUnlock()
	return d.write
}

// SetDrivers replaces the read and write drivers with new queriers.
func (d *DB) SetDrivers(read, write Querier) {
	d.driverMtx.Lock()
	defer d.driverMtx.Unlock()
	d.read = newConnDriver(read)
	d.write = newConnDriver(write)
}

// Error is [ErrDB], the error a failed database call returns once its
// cause is logged. When the cause is a canceled context (the client left,
// the server stops), the error also matches [context.Canceled], so that
// callers logging it again are demoted to debug by the logger like the
// cause was: not a fault to look into.
func Error(cause error) error {
	if errors.Is(cause, context.Canceled) {
		return canceledError{cause: cause}
	}
	return ErrDB
}

// IsErrNotFound checks if the error is a "not found" error.
func IsErrNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

// IsErrTxClosed checks if the error is a "transaction already closed" error.
func IsErrTxClosed(err error) bool {
	return errors.Is(err, pgx.ErrTxClosed)
}

// IsUniqueViolation checks if the error is a unique violation error.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var e *pgconn.PgError
	if errors.As(err, &e) && e.Code == pgerrcode.UniqueViolation {
		return true
	}
	return false
}

// IsUniqueViolationOn checks if the error is a unique violation of the
// named constraint or unique index — for tables with several unique
// constraints, to tell which one was violated.
func IsUniqueViolationOn(err error, constraint string) bool {
	var e *pgconn.PgError
	return errors.As(err, &e) && e.Code == pgerrcode.UniqueViolation && e.ConstraintName == constraint
}

// IsForeignKeyViolation checks if the error is a foreign-key violation —
// i.e. an INSERT or UPDATE referenced a row that does not exist, or a
// DELETE was blocked by ON DELETE RESTRICT because dependent rows still
// exist (a code of its own since PostgreSQL 18).
func IsForeignKeyViolation(err error) bool {
	if err == nil {
		return false
	}
	var e *pgconn.PgError
	return errors.As(err, &e) &&
		(e.Code == pgerrcode.ForeignKeyViolation || e.Code == pgerrcode.RestrictViolation)
}

type connDriver struct {
	conn Querier
	repo repository.TXQuerier
}

func newConnDriver(conn Querier) Driver {
	return &connDriver{
		conn: conn,
		repo: repository.New(conn),
	}
}

func (d *connDriver) GetConn() Querier {
	return d.conn
}

func (d *connDriver) GetRepository() repository.TXQuerier {
	return d.repo
}

// canceledError is the [Error] of a canceled context: it reads and
// matches as [ErrDB], and unwraps to its cause.
type canceledError struct {
	cause error
}

// Error is the message of [ErrDB].
func (e canceledError) Error() string {
	return ErrDB.Error()
}

// Is tells it is [ErrDB].
func (e canceledError) Is(target error) bool {
	return target == ErrDB
}

// Unwrap is the canceled cause.
func (e canceledError) Unwrap() error {
	return e.cause
}
