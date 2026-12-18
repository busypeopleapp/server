package erasures_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/testhelpers"
	erasuresMock "busypeople.tech/server/testhelpers/mocks/internals/erasures"
)

type mocks struct {
	adminLogs  *erasuresMock.AdminLogs
	broker     *erasuresMock.Broker
	files      *erasuresMock.Files
	workspaces *erasuresMock.Workspaces
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*erasures.Instance, mocks) {
	t.Helper()

	dbDriver, _, writeMock := testhelpers.GetTestDB(t)
	m := mocks{
		adminLogs:  erasuresMock.NewAdminLogs(t),
		broker:     erasuresMock.NewBroker(t),
		files:      erasuresMock.NewFiles(t),
		workspaces: erasuresMock.NewWorkspaces(t),
		write:      writeMock,
	}
	return erasures.New(m.adminLogs, m.broker, m.files, m.workspaces, dbDriver, zap.NewNop()), m
}
