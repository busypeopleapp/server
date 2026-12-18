package chats_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	chatsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/chats"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func getInstance(t testing.TB) (*chats.Resources, *chatsMocks.Chats) {
	t.Helper()
	r, m, _ := getInstanceWithGuests(t)
	return r, m
}

func getInstanceWithGuests(t testing.TB) (*chats.Resources, *chatsMocks.Chats, *chatsMocks.Guests) {
	t.Helper()
	m, g := chatsMocks.NewChats(t), chatsMocks.NewGuests(t)
	return chats.New(m, testhelpers.GetTestApps(t), g, zap.NewNop()), m, g
}

// wsUser builds the authenticated workspace user input of `user`, a
// workspace admin or not.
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
