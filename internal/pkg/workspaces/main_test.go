package workspaces_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

type mocks struct {
	adminLogs  *wsMock.AdminLogs
	broker     *wsMock.Broker
	plans      *wsMock.Plans
	settings   *wsMock.Settings
	wsSettings *wsMock.WorkspaceSettings
	store      *cachestoreMock.Storer
	read       pgxmock.PgxConnIface
	write      pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*workspaces.Instance, mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	m := mocks{
		adminLogs:  wsMock.NewAdminLogs(t),
		broker:     wsMock.NewBroker(t),
		plans:      wsMock.NewPlans(t),
		settings:   wsMock.NewSettings(t),
		wsSettings: wsMock.NewWorkspaceSettings(t),
		store:      cachestoreMock.NewStorer(t),
		read:       readMock,
		write:      writeMock,
	}

	i := workspaces.New(
		m.adminLogs,
		m.broker,
		m.plans,
		m.settings,
		m.wsSettings,
		m.store,
		dbDriver,
		zap.NewNop(),
	)

	// Every name is used unless a test says otherwise.
	m.wsSettings.On("DisabledNameField", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return("", nil).Maybe()
	// Every email domain is allowed unless a test says otherwise.
	m.wsSettings.On("EmailDomains", mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	t.Cleanup(func() {
		m.adminLogs.AssertExpectations(t)
		m.broker.AssertExpectations(t)
		m.plans.AssertExpectations(t)
		m.settings.AssertExpectations(t)
		m.store.AssertExpectations(t)
	})

	return i, m
}

func getWorkspace(t testing.TB) (workspaces.Workspace, mocks) {
	t.Helper()

	i, m := getInstance(t)

	testhelpers.ExpectCacheGetWorkspaceBySlug(t, m.store, m.read, "test-slug")

	ws, err := i.GetBySlug(t.Context(), "test-slug")
	require.NoError(t, err)

	return ws, m
}
