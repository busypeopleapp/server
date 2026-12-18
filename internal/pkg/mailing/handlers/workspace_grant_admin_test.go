package handlers_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
	workspacesMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

// captureHandler starts the lifecycle and returns the broker.MessageHandler
// the module registered for the given message type.
func captureHandler(t *testing.T, m *mocks, msgType messages.Type) broker.MessageHandler {
	t.Helper()

	var captured broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, msgType, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			captured = args.Get(3).(broker.MessageHandler)
		}).
		Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil).Maybe()
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Return().Maybe()

	require.NoError(t, m.lc.Start(t.Context()))
	require.NotNil(t, captured)
	return captured
}

func newWorkspaceGrantAdminEnvelope(t *testing.T, workspace types.NullIDV7, userID types.IDV7) *messages.Envelope {
	t.Helper()
	data, err := json.Marshal(&messages.WorkspaceGrantAdmin{
		WorkspaceID: workspace,
		UserID:      userID,
	})
	require.NoError(t, err)
	return &messages.Envelope{Type: messages.TypeWorkspaceGrantAdmin, Data: data}
}

func newMockUser(t *testing.T, userID types.IDV7) *usersMocks.User {
	t.Helper()
	usr := usersMocks.NewUser(t)
	usr.On("ID").Return(userID).Maybe()
	usr.On("HasPassword").Return(true).Maybe()
	usr.On("Locale").Return(i18n.DefaultLocale).Maybe()
	usr.On("GetNames", mock.Anything, mock.Anything).Return(users.Names{}, nil).Maybe()
	return usr
}

func newMockWorkspace(t *testing.T, wsID types.IDV7) *workspacesMocks.Workspace {
	t.Helper()
	ws := workspacesMocks.NewWorkspace(t)
	ws.On("ID").Return(wsID).Maybe()
	ws.On("Name").Return("Test Workspace").Maybe()
	ws.On("NullID").Return(types.NullIDV7{Valid: true, IDV7: wsID}).Maybe()
	return ws
}

func Test_HandleWorkspaceGrantAdmin_HappyPath(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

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

	err := handler(t.Context(), nil, newWorkspaceGrantAdminEnvelope(t, types.NewNullIDV7FromIDV7(&wsID), userID))
	require.NoError(t, err)
}

func Test_HandleWorkspaceGrantAdmin_InstanceAdminHappyPath(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

	userID := types.NewIDV7Random()
	mailID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(mailID, nil).Once()

	err := handler(t.Context(), nil, newWorkspaceGrantAdminEnvelope(t, types.NullIDV7{}, userID))
	require.NoError(t, err)
}

func Test_HandleWorkspaceGrantAdmin_SkipsWhenMailingDisabled(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

	m.mailing.On("Enabled", mock.Anything).Return(false).Once()

	err := handler(
		t.Context(),
		nil,
		newWorkspaceGrantAdminEnvelope(t, types.NewNullIDV7Random(), types.NewIDV7Random()),
	)
	require.NoError(t, err)
}

func Test_HandleWorkspaceGrantAdmin_EnvelopeMismatch(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()

	bad := &messages.Envelope{Type: messages.TypeUserCreated, Data: []byte("{}")}
	err := handler(t.Context(), nil, bad)
	require.Error(t, err)
	require.ErrorIs(t, err, messages.ErrUnexpectedMessageType)
}

func Test_HandleWorkspaceGrantAdmin_UserGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newWorkspaceGrantAdminEnvelope(t, types.NewNullIDV7FromIDV7(&wsID), userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get user")
}

func Test_HandleWorkspaceGrantAdmin_WorkspaceGetError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(nil, errors.New("db error")).Once()

	err := handler(t.Context(), nil, newWorkspaceGrantAdminEnvelope(t, types.NewNullIDV7FromIDV7(&wsID), userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to get workspace")
}

func Test_HandleWorkspaceGrantAdmin_NewMailError(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceGrantAdmin)

	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.users.On("Get", mock.Anything, userID, mock.Anything).
		Return(newMockUser(t, userID), nil).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).
		Return(newMockWorkspace(t, wsID), nil).Once()
	m.mailing.On("NewMail", mock.Anything, mock.Anything, mock.Anything).
		Return(types.IDV7{}, errors.New("queue full")).Once()

	err := handler(t.Context(), nil, newWorkspaceGrantAdminEnvelope(t, types.NewNullIDV7FromIDV7(&wsID), userID))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to enqueue mail")
}
