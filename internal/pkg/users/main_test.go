package users_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	usersMock "busypeople.tech/server/testhelpers/mocks/internals/users"
)

type mocks struct {
	adminLogs *usersMock.AdminLogs
	broker    *usersMock.Broker
	cache     *cachestoreMock.Storer
	read      pgxmock.PgxConnIface
	write     pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*users.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	m := &mocks{
		adminLogs: usersMock.NewAdminLogs(t),
		broker:    usersMock.NewBroker(t),
		cache:     cachestoreMock.NewStorer(t),
		read:      readMock,
		write:     writeMock,
	}

	i := users.New(m.adminLogs, m.broker, m.cache, dbDriver, zap.NewNop())

	t.Cleanup(func() {
		m.adminLogs.AssertExpectations(t)
		m.broker.AssertExpectations(t)
		m.cache.AssertExpectations(t)
	})

	return i, m
}
