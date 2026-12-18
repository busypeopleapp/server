package mailing_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/testhelpers"
	mailingMocks "busypeople.tech/server/testhelpers/mocks/internals/mailing"
)

type mocks struct {
	read       pgxmock.PgxConnIface
	broker     *mailingMocks.Broker
	settings   *mailingMocks.Settings
	users      *mailingMocks.Users
	workspaces *mailingMocks.Workspaces
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*mailing.Instance, *mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	brokerMock := mailingMocks.NewBroker(t)
	settingsMock := mailingMocks.NewSettings(t)
	usersMock := mailingMocks.NewUsers(t)
	workspacesMock := mailingMocks.NewWorkspaces(t)

	t.Cleanup(func() {
		brokerMock.AssertExpectations(t)
		settingsMock.AssertExpectations(t)
		usersMock.AssertExpectations(t)
		workspacesMock.AssertExpectations(t)
	})

	instance := mailing.New(
		brokerMock,
		settingsMock,
		usersMock,
		workspacesMock,
		dbDriver,
		zap.NewNop(),
	)

	return instance, &mocks{
		read:       readMock,
		broker:     brokerMock,
		settings:   settingsMock,
		users:      usersMock,
		workspaces: workspacesMock,
		write:      writeMock,
	}
}
