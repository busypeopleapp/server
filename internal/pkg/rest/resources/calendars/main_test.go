package calendars_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/calendars"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	calendarsMocks "busypeople.tech/server/testhelpers/mocks/internals/rest/resources/calendars"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func getInstance(t testing.TB) (*calendars.Resources, *calendarsMocks.Calendars) {
	t.Helper()
	m := calendarsMocks.NewCalendars(t)
	return calendars.New(
		m,
		testhelpers.GetTestApps(t),
		rest.Config{PublicURL: "https://api.example.com/"},
		zap.NewNop(),
	), m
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

func restType(t *testing.T, err error) resterrors.ErrorType {
	t.Helper()
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok, "not a REST error: %v", err)
	return restErr.Type
}
