package storage_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

type mocks struct {
	cache *cachestoreMock.Storer
	read  pgxmock.PgxConnIface
	write pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*storage.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	cache := cachestoreMock.NewStorer(t)

	t.Cleanup(func() {
		cache.AssertExpectations(t)
	})

	i := storage.New(cache, dbDriver, nil, zap.NewNop())

	return i, &mocks{
		cache: cache,
		read:  readMock,
		write: writeMock,
	}
}
