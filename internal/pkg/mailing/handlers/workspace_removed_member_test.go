package handlers_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
)

func newWorkspaceRemovedMemberEnvelope(t *testing.T, wsID, userID types.IDV7) *messages.Envelope {
	t.Helper()
	data, err := json.Marshal(&messages.WorkspaceRemovedMember{
		WorkspaceID: wsID,
		UserID:      userID,
	})
	require.NoError(t, err)
	return &messages.Envelope{Type: messages.TypeWorkspaceRemovedMember, Data: data}
}

func Test_HandleWorkspaceRemovedMember_HappyPath(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceRemovedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()
	mailID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(mailID, nil).Once()

	err := handler(t.Context(), nil, newWorkspaceRemovedMemberEnvelope(t, wsID, userID))
	require.NoError(t, err)
}

func Test_HandleWorkspaceRemovedMember_SkipsWhenMailingDisabled(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceRemovedMember)

	m.mailing.On("Enabled", mock.Anything).Return(false).Once()

	err := handler(
		t.Context(),
		nil,
		newWorkspaceRemovedMemberEnvelope(t, types.NewIDV7Random(), types.NewIDV7Random()),
	)
	require.NoError(t, err)
}

func Test_HandleWorkspaceRemovedMember_EnvelopeMismatch(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceRemovedMember)

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()

	bad := &messages.Envelope{Type: messages.TypeUserCreated, Data: []byte("{}")}
	err := handler(t.Context(), nil, bad)
	require.Error(t, err)
	require.ErrorIs(t, err, messages.ErrUnexpectedMessageType)
}

func Test_HandleWorkspaceRemovedMember_UserGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceRemovedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newWorkspaceRemovedMemberEnvelope(t, wsID, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get user")
}

func Test_HandleWorkspaceRemovedMember_WorkspaceGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceRemovedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newWorkspaceRemovedMemberEnvelope(t, wsID, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get workspace")
}

func Test_HandleWorkspaceRemovedMember_NewMailError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceRemovedMember)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(types.IDV7{}, errors.New("queue full")).Once()

	err := handler(t.Context(), nil, newWorkspaceRemovedMemberEnvelope(t, wsID, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to enqueue mail")
}
