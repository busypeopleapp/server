package domains_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_Add(t *testing.T) {
	ws, admin := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("adds a pending domain, normalized, with its record", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("xn--bcher-kva.example")
		r.ws = ws
		m.write.ExpectQuery("-- name: CountWorkspaceDomains").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: InsertWorkspaceDomain").WithArgs(ws, "xn--bcher-kva.example", pgxmock.AnyArg()).
			WillReturnRows(r.rows())
		expectLog(m, repository.AdminLogActionCreate, r.id, "", &admin)

		d, err := i.Add(t.Context(), ws, " Bücher.Example. ", admin)
		require.NoError(t, err)
		assert.Equal(t, domains.StatusPending, d.Status)
		assert.Equal(t, "_busypeople-verification.xn--bcher-kva.example", d.RecordName)
		assert.Equal(t, "busypeople-verification=tok", d.RecordValue)
	})

	t.Run("refuses what is not a domain", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Add(t.Context(), ws, "localhost", admin)
		require.ErrorIs(t, err, domains.ErrInvalidDomain)
	})

	t.Run("refuses a domain too many", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: CountWorkspaceDomains").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(domains.MaxDomains)))
		_, err := i.Add(t.Context(), ws, "example.com", admin)
		require.ErrorIs(t, err, domains.ErrTooManyDomains)
	})

	t.Run("refuses a domain added already", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectQuery("-- name: CountWorkspaceDomains").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectQuery("-- name: InsertWorkspaceDomain").WithArgs(ws, "example.com", pgxmock.AnyArg()).
			WillReturnError(&pgconn.PgError{Code: "23505"})
		_, err := i.Add(t.Context(), ws, "example.com", admin)
		require.ErrorIs(t, err, domains.ErrDomainExists)
	})
}

func TestInstance_Verify(t *testing.T) {
	admin := types.NewIDV7Random()
	expectDomain := func(m *mocks, r row) {
		m.read.ExpectQuery("-- name: SelectWorkspaceDomain :one").WithArgs(r.id, r.ws).WillReturnRows(r.rows())
	}
	expectElsewhere := func(m *mocks, r row, taken bool) {
		m.write.ExpectQuery("-- name: WorkspaceDomainVerifiedElsewhere").WithArgs(r.domain, r.ws).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(taken))
	}

	t.Run("verifies a domain whose record holds its token", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		expectDomain(m, r)
		expectElsewhere(m, r, false)
		expectTXT(m, "example.com", []string{"v=spf1 -all", " busypeople-verification=tok "}, nil)
		now := time.Now()
		verified := r
		verified.verified = &now
		m.write.ExpectQuery("-- name: VerifyWorkspaceDomain").WithArgs(r.id, r.ws).WillReturnRows(verified.rows())
		expectLog(m, repository.AdminLogActionUpdate, r.id, "verified", &admin)

		d, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.NoError(t, err)
		assert.Equal(t, domains.StatusVerified, d.Status)
	})

	t.Run("a record without the token is not found", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		expectDomain(m, r)
		expectElsewhere(m, r, false)
		expectTXT(m, "example.com", []string{"busypeople-verification=other"}, nil)
		_, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.ErrorIs(t, err, domains.ErrRecordNotFound)
	})

	t.Run("no such name is not found", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		expectDomain(m, r)
		expectElsewhere(m, r, false)
		expectTXT(m, "example.com", nil, errNoSuchName)
		_, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.ErrorIs(t, err, domains.ErrRecordNotFound)
	})

	t.Run("a DNS failure is told apart", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		expectDomain(m, r)
		expectElsewhere(m, r, false)
		expectTXT(m, "example.com", nil, errors.New("timeout"))
		_, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.ErrorIs(t, err, domains.ErrLookupFailed)
	})

	t.Run("a domain another workspace verified is taken, without a lookup", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		expectDomain(m, r)
		expectElsewhere(m, r, true)
		_, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.ErrorIs(t, err, domains.ErrDomainTaken)
	})

	t.Run("another workspace verifying it meanwhile takes it", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		expectDomain(m, r)
		expectElsewhere(m, r, false)
		expectTXT(m, "example.com", []string{"busypeople-verification=tok"}, nil)
		m.write.ExpectQuery("-- name: VerifyWorkspaceDomain").WithArgs(r.id, r.ws).
			WillReturnError(&pgconn.PgError{Code: "23505"})
		_, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.ErrorIs(t, err, domains.ErrDomainTaken)
	})

	t.Run("a domain of another workspace is not found", func(t *testing.T) {
		i, m := getInstance(t)
		r := newRow("example.com")
		m.read.ExpectQuery("-- name: SelectWorkspaceDomain :one").WithArgs(r.id, r.ws).WillReturnError(pgx.ErrNoRows)
		_, err := i.Verify(t.Context(), r.ws, r.id, admin)
		require.ErrorIs(t, err, domains.ErrNoSuchDomain)
	})
}

func TestInstance_Remove(t *testing.T) {
	admin := types.NewIDV7Random()
	i, m := getInstance(t)
	r := newRow("example.com")
	m.write.ExpectQuery("-- name: SelectWorkspaceDomain :one").WithArgs(r.id, r.ws).WillReturnRows(r.rows())
	m.write.ExpectExec("-- name: DeleteWorkspaceDomain").WithArgs(r.id, r.ws).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectLog(m, repository.AdminLogActionDelete, r.id, "", &admin)
	require.NoError(t, i.Remove(t.Context(), r.ws, r.id, admin))

	m.write.ExpectQuery("-- name: SelectWorkspaceDomain :one").WithArgs(r.id, r.ws).WillReturnError(pgx.ErrNoRows)
	require.ErrorIs(t, i.Remove(t.Context(), r.ws, r.id, admin), domains.ErrNoSuchDomain)
}

func TestInstance_Covers(t *testing.T) {
	i, m := getInstance(t)
	ws := types.NewIDV7Random()
	m.read.ExpectQuery("-- name: WorkspaceDomainCovered").WithArgs(ws, "example.com").
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
	covered, err := i.Covers(t.Context(), ws, "Jane@Example.COM")
	require.NoError(t, err)
	assert.True(t, covered)

	covered, err = i.Covers(t.Context(), ws, "not an email")
	require.NoError(t, err)
	assert.False(t, covered)
}

func TestInstance_CheckOnce(t *testing.T) {
	i, m := getInstance(t)
	now := time.Now()
	found, gone, failing := newRow("found.example"), newRow("gone.example"), newRow("failing.example")
	for _, r := range []*row{&found, &gone, &failing} {
		r.verified = &now
	}
	rows := pgxmock.NewRows(domainColumns)
	for _, r := range []row{found, gone, failing} {
		rows.AddRow(
			r.id,
			r.ws,
			r.domain,
			"tok",
			now,
			db.FromTimePTR(r.verified),
			db.FromTimePTR(nil),
			db.FromTimePTR(nil),
		)
	}
	m.write.ExpectQuery("-- name: ClaimWorkspaceDomainsToCheck").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	expectTXT(m, "found.example", []string{"busypeople-verification=tok"}, nil)
	m.write.ExpectExec("-- name: ResumeWorkspaceDomain").WithArgs(found.id).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectLog(m, repository.AdminLogActionUpdate, found.id, "verified", nil)

	expectTXT(m, "gone.example", nil, errNoSuchName)
	m.write.ExpectExec("-- name: SuspendWorkspaceDomain").WithArgs(gone.id).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectLog(m, repository.AdminLogActionUpdate, gone.id, "suspended", nil)

	expectTXT(m, "failing.example", nil, errors.New("SERVFAIL"))

	released := newRow("old.example")
	m.write.ExpectQuery("-- name: ReleaseWorkspaceDomains").WithArgs(pgxmock.AnyArg()).WillReturnRows(released.rows())
	expectLog(m, repository.AdminLogActionUpdate, released.id, "pending", nil)

	i.CheckOnce(t.Context())
}
