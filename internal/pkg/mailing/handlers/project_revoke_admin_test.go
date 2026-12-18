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

func newProjectRevokeAdminEnvelope(t *testing.T, projectID, userID types.IDV7) *messages.Envelope {
	t.Helper()
	data, err := json.Marshal(&messages.ProjectRevokeAdmin{
		ProjectID: projectID,
		UserID:    userID,
	})
	require.NoError(t, err)
	return &messages.Envelope{Type: messages.TypeProjectRevokeAdmin, Data: data}
}

func Test_HandleProjectRevokeAdmin_HappyPath(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectRevokeAdmin)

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

	err := handler(t.Context(), nil, newProjectRevokeAdminEnvelope(t, pid, userID))
	require.NoError(t, err)
}

func Test_HandleProjectRevokeAdmin_SkipsWhenMailingDisabled(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectRevokeAdmin)

	m.mailing.On("Enabled", mock.Anything).Return(false).Once()

	err := handler(
		t.Context(),
		nil,
		newProjectRevokeAdminEnvelope(t, types.NewIDV7Random(), types.NewIDV7Random()),
	)
	require.NoError(t, err)
}

func Test_HandleProjectRevokeAdmin_UserGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeProjectRevokeAdmin)

	pid := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newProjectRevokeAdminEnvelope(t, pid, userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get user")
}
