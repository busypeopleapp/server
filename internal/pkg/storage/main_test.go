package storage_test

import (
	"context"
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	storageMock "busypeople.tech/server/testhelpers/mocks/internals/storage"
)

type mocks struct {
	cache      *cachestoreMock.Storer
	read       pgxmock.PgxConnIface
	workspaces *storageMock.Workspaces
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*storage.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	cache := cachestoreMock.NewStorer(t)
	workspaces := storageMock.NewWorkspaces(t)

	t.Cleanup(func() {
		cache.AssertExpectations(t)
	})

	i := storage.New(workspaces, cache, dbDriver, nil, zap.NewNop())

	return i, &mocks{
		cache:      cache,
		read:       readMock,
		workspaces: workspaces,
		write:      writeMock,
	}
}

// expectAssignDefault expects the workspaces waiting for a storage to get
// the default one; the function returned tells whether their caches were
// dropped.
func expectAssignDefault(m *mocks) func() bool {
	dropped := false
	m.workspaces.On("AssignDefaultStorage", mock.Anything, mock.Anything).
		Return(func(context.Context) { dropped = true }, nil).Once()
	return func() bool { return dropped }
}
