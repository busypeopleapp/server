package workspacepurge_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/workspacepurge"
	"busypeople.tech/server/testhelpers"
	purgeMock "busypeople.tech/server/testhelpers/mocks/internals/workspacepurge"
)

type mocks struct {
	files      *purgeMock.Files
	workspaces *purgeMock.Workspaces
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*workspacepurge.Instance, mocks) {
	t.Helper()

	dbDriver, _, writeMock := testhelpers.GetTestDB(t)
	m := mocks{
		files:      purgeMock.NewFiles(t),
		workspaces: purgeMock.NewWorkspaces(t),
		write:      writeMock,
	}
	return workspacepurge.New(m.files, m.workspaces, dbDriver, zap.NewNop()), m
}
