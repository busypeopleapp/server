package handlers_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func newProjectAddedMemberEnvelope(t *testing.T, projectID, userID types.IDV7) *messages.Envelope {
	t.Helper()
	data, err := json.Marshal(&messages.ProjectAddedMember{
		ProjectID: projectID,
		UserID:    userID,
	})
	require.NoError(t, err)
	return &messages.Envelope{Type: messages.TypeProjectAddedMember, Data: data}
}

// newMockProject builds a `projects.Project` mock that exposes the
// minimum surface a mail-handler test exercises: ID, Name, and
// Workspace (used by the handler to look up the workspace context for
// the user's name resolution).
func newMockProject(t *testing.T, projectID, wsID types.IDV7) *projectsMocks.Project {
	t.Helper()
	p := projectsMocks.NewProject(t)
	p.On("ID").Return(projectID).Maybe()
	p.On("Name").Return("Test Project").Maybe()
	p.On("Workspace").Return(wsID).Maybe()
	return p
}

func Test_HandleProjectAddedMember_HappyPath(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	pid := types.NewIDV7Random()
	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()
	mailID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.projects.On("Get", mock.Anything, pid, mock.Anything).
		Return(newMockProject(t, pid, wsID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(mailID, nil).Once()

	err := handler(t.Context(), nil, newProjectAddedMemberEnvelope(t, pid, userID))
	require.NoError(t, err)
}

func Test_HandleProjectAddedMember_SkipsWhenMailingDisabled(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	m.mailing.On("Enabled", mock.Anything).Return(false).Once()

	err := handler(
		t.Context(),
		nil,
		newProjectAddedMemberEnvelope(t, types.NewIDV7Random(), types.NewIDV7Random()),
	)
	require.NoError(t, err)
}

func Test_HandleProjectAddedMember_EnvelopeMismatch(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()

	bad := &messages.Envelope{Type: messages.TypeUserCreated, Data: []byte("{}")}
	err := handler(t.Context(), nil, bad)
	require.Error(t, err)
	require.ErrorIs(t, err, messages.ErrUnexpectedMessageType)
}

func Test_HandleProjectAddedMember_UserGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	pid := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newProjectAddedMemberEnvelope(t, pid, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get user")
}

func Test_HandleProjectAddedMember_ProjectGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	pid := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.projects.On("Get", mock.Anything, pid, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newProjectAddedMemberEnvelope(t, pid, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get project")
}

func Test_HandleProjectAddedMember_WorkspaceGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	pid := types.NewIDV7Random()
	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.projects.On("Get", mock.Anything, pid, mock.Anything).
		Return(newMockProject(t, pid, wsID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newProjectAddedMemberEnvelope(t, pid, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get workspace")
}

func Test_HandleProjectAddedMember_NewMailError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)

	pid := types.NewIDV7Random()
	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.projects.On("Get", mock.Anything, pid, mock.Anything).
		Return(newMockProject(t, pid, wsID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(types.IDV7{}, errors.New("queue full")).Once()

	err := handler(t.Context(), nil, newProjectAddedMemberEnvelope(t, pid, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to enqueue mail")
}

func Test_HandleProjectAddedMember_NoMailWithWorkspace(t *testing.T) {
	// Joined along with the workspace: its mail lists the project.
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)
	m.mailing.On("Enabled", mock.Anything).Return(true).Maybe()
	data, err := json.Marshal(&messages.ProjectAddedMember{
		ProjectID: types.NewIDV7Random(), UserID: types.NewIDV7Random(), WithWorkspace: true,
	})
	require.NoError(t, err)
	require.NoError(t, handler(t.Context(), nil,
		&messages.Envelope{Type: messages.TypeProjectAddedMember, Data: data}))
}

func Test_HandleProjectAddedMember_NoMailBeforeTheAccountIsSet(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectAddedMember)
	userID := types.NewIDV7Random()
	pending := usersMocks.NewUser(t)
	pending.On("HasPassword").Return(false).Once()
	m.mailing.On("Enabled", mock.Anything).Return(true).Maybe()
	m.users.On("Get", mock.Anything, userID, mock.Anything).Return(pending, nil).Once()
	require.NoError(t, handler(t.Context(), nil, newProjectAddedMemberEnvelope(t, types.NewIDV7Random(), userID)))
}
