package auth_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/testhelpers"
	authMocks "busypeople.tech/server/testhelpers/mocks/internals/auth"
	"busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

type mocks struct {
	read     pgxmock.PgxConnIface
	write    pgxmock.PgxConnIface
	store    *cachestore.Storer
	settings *authMocks.Settings
	users    *authMocks.Users
	broker   *authMocks.Broker
	geoip    *authMocks.GeoIP
}

func getInstance(t testing.TB) (*auth.I, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	store := cachestore.NewStorer(t)
	settings := authMocks.NewSettings(t)
	users := authMocks.NewUsers(t)
	broker := authMocks.NewBroker(t)
	geoip := authMocks.NewGeoIP(t)

	t.Cleanup(func() {
		store.AssertExpectations(t)
		settings.AssertExpectations(t)
	})

	i := auth.New(
		settings,
		users,
		broker,
		geoip,
		store,
		dbDriver,
		zap.NewNop(),
	)

	return i, &mocks{
		read:     readMock,
		write:    writeMock,
		store:    store,
		settings: settings,
		users:    users,
		broker:   broker,
		geoip:    geoip,
	}
}
