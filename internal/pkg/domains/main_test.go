package domains_test

import (
	"net"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	domainsMocks "busypeople.tech/server/testhelpers/mocks/internals/domains"
)

var domainColumns = []string{
	"id",
	"workspace",
	"domain",
	"token",
	"created",
	"verified_at",
	"last_checked_at",
	"suspended_at",
}

type mocks struct {
	adminLogs *domainsMocks.AdminLogs
	resolver  *domainsMocks.Resolver
	read      pgxmock.PgxConnIface
	write     pgxmock.PgxConnIface
}

func getInstance(t *testing.T) (*domains.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		adminLogs: domainsMocks.NewAdminLogs(t),
		resolver:  domainsMocks.NewResolver(t),
		read:      read,
		write:     write,
	}
	t.Cleanup(func() {
		if err := read.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		if err := write.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})
	return domains.New(m.adminLogs, m.resolver, dbDriver, zap.NewNop()), m
}

// row is a domain of ws with token "tok"; verified and suspended when not
// nil.
type row struct {
	id, ws              types.IDV7
	domain              string
	verified, suspended *time.Time
}

func (r row) rows() *pgxmock.Rows {
	return pgxmock.NewRows(domainColumns).AddRow(r.id, r.ws, r.domain, "tok", time.Now(),
		db.FromTimePTR(r.verified), db.FromTimePTR(nil), db.FromTimePTR(r.suspended))
}

func newRow(domain string) row {
	return row{id: types.NewIDV7Random(), ws: types.NewIDV7Random(), domain: domain}
}

// expectLog expects an admin log entry on a domain, with status (empty for
// none) and admin (nil for the daily checks).
func expectLog(m *mocks, action repository.AdminLogAction, id types.IDV7, status string, admin *types.IDV7) {
	m.adminLogs.On("Create", mock.Anything, mock.MatchedBy(func(p adminlogs.CreateParams) bool {
		return p.Action == action && p.SubjectID == id.String() &&
			p.SubjectType == repository.AdminLogSubjectTypeWorkspaceDomain &&
			p.Metadata["status"] == status && (admin == nil) == (p.Admin == nil)
	})).Return(nil, nil).Once()
}

// expectTXT makes the TXT record of domain answer records, or err.
func expectTXT(m *mocks, domain string, records []string, err error) {
	m.resolver.On("LookupTXT", mock.Anything, domains.RecordPrefix+"."+domain).Return(records, err).Once()
}

var errNoSuchName = &net.DNSError{Err: "no such host", IsNotFound: true}
