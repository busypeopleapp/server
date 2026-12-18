package documents_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/testhelpers"
	documentsMock "busypeople.tech/server/testhelpers/mocks/internals/documents"
)

type mocks struct {
	broker       *documentsMock.Broker
	files        *documentsMock.Files
	integrations *documentsMock.IntegrationEvents
	labels       *documentsMock.Labels
	notifs       *documentsMock.Notifications
	projects     *documentsMock.Projects
	plans        *documentsMock.Plans
	realtime     *documentsMock.Realtime
	workspaces   *documentsMock.Workspaces
	wsSettings   *documentsMock.WorkspaceSettings
	read         pgxmock.PgxConnIface
	write        pgxmock.PgxConnIface
}

func getInstance(t testing.TB) (*documents.Instance, mocks) {
	t.Helper()

	dbDriver, readMock, writeMock := testhelpers.GetTestDB(t)
	i, m := getInstanceWithDB(t, dbDriver)
	m.read, m.write = readMock, writeMock
	return i, m
}

// getInstanceWithDB is getInstance on a given database.
func getInstanceWithDB(t testing.TB, handler db.Handler) (*documents.Instance, mocks) {
	t.Helper()

	m := mocks{
		broker:       documentsMock.NewBroker(t),
		files:        documentsMock.NewFiles(t),
		integrations: documentsMock.NewIntegrationEvents(t),
		labels:       documentsMock.NewLabels(t),
		notifs:       documentsMock.NewNotifications(t),
		projects:     documentsMock.NewProjects(t),
		plans:        documentsMock.NewPlans(t),
		realtime:     documentsMock.NewRealtime(t),
		workspaces:   documentsMock.NewWorkspaces(t),
		wsSettings:   documentsMock.NewWorkspaceSettings(t),
	}

	// Integration changes are tested where they are published.
	m.integrations.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	i := documents.New(
		m.broker,
		m.files,
		m.notifs,
		m.projects,
		m.plans,
		m.realtime,
		m.workspaces,
		m.wsSettings,
		m.labels,
		m.integrations,
		handler,
		zap.NewNop(),
	)

	t.Cleanup(func() {
		m.broker.AssertExpectations(t)
		m.files.AssertExpectations(t)
		m.labels.AssertExpectations(t)
		m.notifs.AssertExpectations(t)
		m.projects.AssertExpectations(t)
		m.plans.AssertExpectations(t)
		m.workspaces.AssertExpectations(t)
	})

	return i, m
}
