package notifications_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/testhelpers"
	notificationsMocks "busypeople.tech/server/testhelpers/mocks/internals/notifications"
)

type mocks struct {
	broker     *notificationsMocks.Broker
	mailing    *notificationsMocks.Mailing
	users      *notificationsMocks.Users
	workspaces *notificationsMocks.Workspaces
	realtime   *notificationsMocks.Realtime
	settings   *notificationsMocks.WorkspaceSettings
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*notifications.Instance, *mocks) {
	t.Helper()
	dbDriver, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		broker:     notificationsMocks.NewBroker(t),
		mailing:    notificationsMocks.NewMailing(t),
		users:      notificationsMocks.NewUsers(t),
		workspaces: notificationsMocks.NewWorkspaces(t),
		realtime:   notificationsMocks.NewRealtime(t),
		settings:   notificationsMocks.NewWorkspaceSettings(t),
		read:       read,
		write:      write,
	}
	// Nicknames are used unless a test says otherwise.
	m.settings.On("Bool", mock.Anything, mock.Anything, workspacesettings.UseNicknames).Return(true, nil).Maybe()
	return notifications.New(m.broker, m.mailing, m.users, m.workspaces, m.realtime, m.settings, dbDriver,
		zap.NewNop()), m
}
