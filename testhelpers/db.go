package testhelpers

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// PgxMockAnyV4 is a mock argument matcher for pgxmock that matches any
// [busypeople.tech/server/pkg/types] value.
type PgxMockAnyV4 struct {
	AllowEmpty bool
}

// Match implements the pgxmock.Argument interface for PgxMockAnyV4.
func (a PgxMockAnyV4) Match(value any) bool {
	id, ok := value.(types.IDV7)
	if !ok {
		return false
	}
	if !a.AllowEmpty && id.Zero() {
		return false
	}
	return true
}

// PgxMockAnyTime is a mock argument matcher for pgxmock that matches any
// [time.Time].
type PgxMockAnyTime struct {
	AllowZero bool
}

// Match implements the pgxmock.Argument interface for PgxMockAnyTime.
func (a PgxMockAnyTime) Match(value any) bool {
	t, ok := value.(time.Time)
	if !ok {
		return false
	}
	if !a.AllowZero && t.IsZero() {
		return false
	}
	return true
}

// PgxMockTimeInRange is a mock argument matcher for pgxmock that matches any
// [time.Time] that is in a range of time from now.
type PgxMockTimeInRange struct {
	Range time.Duration
}

// Match implements the pgxmock.Argument interface for PgxMockAnyTime.
func (a PgxMockTimeInRange) Match(value any) bool {
	t, ok := value.(time.Time)
	if !ok {
		return false
	}
	if math.Abs(float64(time.Since(t))) > float64(a.Range) {
		return false
	}
	return true
}

// PgxMockNullTimeInRange is a mock argument matcher for pgxmock that matches any
// pgtype.Timestamptz that is in a range of time from now.
type PgxMockNullTimeInRange struct {
	Range time.Duration
}

// Match implements the pgxmock.Argument interface for PgxMockAnyTime.
func (a PgxMockNullTimeInRange) Match(value any) bool {
	t, ok := value.(pgtype.Timestamptz)
	if !ok || !t.Valid {
		return false
	}
	if math.Abs(float64(time.Since(t.Time))) > float64(a.Range) {
		return false
	}
	return true
}

// PgxMockV4List is a mock argument matcher for pgxmock that matches a list of
// [busypeople.tech/server/pkg/types.IDV7] values, in any order.
type PgxMockV4List struct {
	List []types.IDV7
}

// Match implements the pgxmock.Argument interface for PgxMockAnyV4.
func (a PgxMockV4List) Match(value any) bool {
	givenList, ok := value.([]types.IDV7)
	if !ok {
		return false
	}
	if len(givenList) != len(a.List) {
		return false
	}
	for i := range a.List {
		if !slices.Contains(givenList, a.List[i]) {
			return false
		}
	}
	return true
}

// ViolationErr returns a psql unique violation error.
func ViolationErr() error {
	return &pgconn.PgError{
		Code:    pgerrcode.UniqueViolation,
		Message: "violates check constraint",
	}
}

// FKViolationErr returns a psql foreign-key violation error, used by
// tests that exercise INSERT/UPDATE paths against a non-existent
// referenced row.
func FKViolationErr() error {
	return &pgconn.PgError{
		Code:    pgerrcode.ForeignKeyViolation,
		Message: "violates foreign key constraint",
	}
}

// GetTestDB creates a mock database handler for testing.
func GetTestDB(t testing.TB) (db.Handler, pgxmock.PgxConnIface, pgxmock.PgxConnIface) {
	t.Helper()
	read, err := pgxmock.NewConn()
	require.NoError(t, err)
	write, err := pgxmock.NewConn()
	require.NoError(t, err)

	t.Cleanup(func() {
		require.NoError(t, read.ExpectationsWereMet())
		require.NoError(t, write.ExpectationsWereMet())
	})

	return db.NewDB(read, write), read, write
}
