package cleaner_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/cleaner"
	"busypeople.tech/server/testhelpers"
	cleanerMocks "busypeople.tech/server/testhelpers/mocks/internals/broker/cleaner"
)

type mocks struct {
	settings *cleanerMocks.Settings
	read     pgxmock.PgxConnIface
	write    pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*cleaner.Instance, mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	m := mocks{
		settings: cleanerMocks.NewSettings(t),
		read:     readMock,
		write:    writeMock,
	}

	i := cleaner.New(m.settings, dbDriver, zap.NewNop())

	t.Cleanup(func() {
		m.settings.AssertExpectations(t)
	})

	return i, m
}
