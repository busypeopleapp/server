package handlers_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

func newWorkspaceAddedMemberEnvelope(t *testing.T, wsID, userID types.IDV7) *messages.Envelope {
	t.Helper()
	data, err := json.Marshal(&messages.WorkspaceAddedMember{
		WorkspaceID: wsID,
		UserID:      userID,
	})
	require.NoError(t, err)
	return &messages.Envelope{Type: messages.TypeWorkspaceAddedMember, Data: data}
}

func Test_HandleWorkspaceAddedMember_HappyPath(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()
	mailID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	apollo := newMockProject(t, types.NewIDV7Random(), wsID)
	apollo.On("ArchivedAt").Return((*time.Time)(nil)).Once()
	m.projects.On("GetUserProjectsInWorkspace", mock.Anything, userID, wsID, mock.Anything).
		Return([]projects.Project{apollo}, nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
		return len(msg.Data.Lines) == 1 && strings.Contains(msg.Data.Lines[0], "Test Project")
	}), mock.Anything).Return(mailID, nil).Once()

	err := handler(t.Context(), nil, newWorkspaceAddedMemberEnvelope(t, wsID, userID))
	require.NoError(t, err)
}

func Test_HandleWorkspaceAddedMember_SkipsUserWithoutPassword(t *testing.T) {
	// Whoever adds someone without a password sends them an invitation
	// to choose one instead.
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	userID := types.NewIDV7Random()
	usr := usersMocks.NewUser(t)
	usr.On("HasPassword").Return(false).Once()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).Return(usr, nil).Once()

	err := handler(t.Context(), nil, newWorkspaceAddedMemberEnvelope(t, types.NewIDV7Random(), userID))
	require.NoError(t, err)
}

func Test_HandleWorkspaceAddedMember_SkipsWhenMailingDisabled(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	m.mailing.On("Enabled", mock.Anything).Return(false).Once()

	err := handler(
		t.Context(),
		nil,
		newWorkspaceAddedMemberEnvelope(t, types.NewIDV7Random(), types.NewIDV7Random()),
	)
	require.NoError(t, err)
}

func Test_HandleWorkspaceAddedMember_EnvelopeMismatch(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()

	bad := &messages.Envelope{Type: messages.TypeUserCreated, Data: []byte("{}")}
	err := handler(t.Context(), nil, bad)
	require.Error(t, err)
	require.ErrorIs(t, err, messages.ErrUnexpectedMessageType)
}

func Test_HandleWorkspaceAddedMember_UserGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newWorkspaceAddedMemberEnvelope(t, wsID, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get user")
}

func Test_HandleWorkspaceAddedMember_WorkspaceGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newWorkspaceAddedMemberEnvelope(t, wsID, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get workspace")
}

func Test_HandleWorkspaceAddedMember_NewMailError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceAddedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	m.projects.On("GetUserProjectsInWorkspace", mock.Anything, userID, wsID, mock.Anything).
		Return([]projects.Project{}, nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(types.IDV7{}, errors.New("queue full")).Once()

	err := handler(t.Context(), nil, newWorkspaceAddedMemberEnvelope(t, wsID, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to enqueue mail")
}
