package home_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/home"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	homeMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/home"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

type mocks struct {
	projects      *homeMocks.Projects
	calendars     *homeMocks.Calendars
	chats         *homeMocks.Chats
	documents     *homeMocks.Documents
	notifications *homeMocks.Notifications
	workHours     *homeMocks.WorkHours
	workspaces    *homeMocks.Workspaces
	store         *cachestoreMocks.Storer
}

func getInstance(t *testing.T) (*home.Resources, *mocks) {
	t.Helper()
	m := &mocks{
		projects:      homeMocks.NewProjects(t),
		calendars:     homeMocks.NewCalendars(t),
		chats:         homeMocks.NewChats(t),
		documents:     homeMocks.NewDocuments(t),
		notifications: homeMocks.NewNotifications(t),
		workHours:     homeMocks.NewWorkHours(t),
		workspaces:    homeMocks.NewWorkspaces(t),
		store:         cachestoreMocks.NewStorer(t),
	}
	return home.New(m.projects, m.calendars, m.chats, m.documents, m.notifications, m.workHours,
		m.workspaces, m.store,
		zap.NewNop()), m
}

// wsUser is the session of a member of a workspace.
func wsUser(t *testing.T, ws, user types.IDV7, admin bool) workspace.AuthenticatedWorkspaceUser {
	t.Helper()
	w := wsMocks.NewWorkspace(t)
	w.On("IsAdmin", mock.Anything, user).Return(admin, nil).Maybe()
	w.On("ID").Return(ws).Maybe()
	var in workspace.AuthenticatedWorkspaceUser
	in.WorkspaceID = ws
	in.Workspace = w
	in.User = testhelpers.GetTestUser(t, user)
	return in
}
