package projects_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	projectsMock "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

type mocks struct {
	adminLogs     *projectsMock.AdminLogs
	broker        *projectsMock.Broker
	labels        *projectsMock.Labels
	integrations  *projectsMock.IntegrationEvents
	live          *projectsMock.Live
	notifications *projectsMock.Notifications
	plans         *projectsMock.Plans
	settings      *projectsMock.Settings
	store         *cachestoreMock.Storer
	workspaces    *projectsMock.Workspaces
	read          pgxmock.PgxConnIface
	write         pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*projects.Instance, mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)

	m := mocks{
		adminLogs:     projectsMock.NewAdminLogs(t),
		broker:        projectsMock.NewBroker(t),
		labels:        projectsMock.NewLabels(t),
		integrations:  projectsMock.NewIntegrationEvents(t),
		live:          projectsMock.NewLive(t),
		notifications: projectsMock.NewNotifications(t),
		plans:         projectsMock.NewPlans(t),
		settings:      projectsMock.NewSettings(t),
		store:         cachestoreMock.NewStorer(t),
		workspaces:    projectsMock.NewWorkspaces(t),
		read:          readMock,
		write:         writeMock,
	}

	// Live events are tested where they are published (projectevents).
	m.live.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	// Integration changes are tested where they are published.
	m.integrations.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	// Tasks have no labels unless a test says otherwise (it then clears
	// m.labels.ExpectedCalls first).
	m.labels.On("TasksLabels", mock.Anything, mock.Anything).Return(map[types.IDV7][]labels.Label{}, nil).Maybe()
	m.labels.On("TasksLabels", mock.Anything, mock.Anything, mock.Anything).
		Return(map[types.IDV7][]labels.Label{}, nil).Maybe()
	i := projects.New(
		m.adminLogs,
		m.broker,
		m.live,
		m.plans,
		m.settings,
		m.workspaces,
		m.labels,
		m.integrations,
		m.notifications,
		m.store,
		dbDriver,
		zap.NewNop(),
	)

	t.Cleanup(func() {
		m.adminLogs.AssertExpectations(t)
		m.broker.AssertExpectations(t)
		m.plans.AssertExpectations(t)
		m.settings.AssertExpectations(t)
		m.store.AssertExpectations(t)
		m.workspaces.AssertExpectations(t)
	})

	return i, m
}

func getProject(t testing.TB) (projects.Project, mocks) {
	t.Helper()

	i, m := getInstance(t)

	pDB := testhelpers.GetTestDBProject(t)
	testhelpers.ExpectCacheGetProject(t, m.store, m.read, pDB.ID)

	p, err := i.Get(t.Context(), pDB.ID)
	require.NoError(t, err)

	return p, m
}
