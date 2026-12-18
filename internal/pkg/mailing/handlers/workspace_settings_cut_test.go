package handlers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/pkg/types"
)

func newWorkspaceSettingsCutEnvelope(t *testing.T, ws types.IDV7, admins []types.IDV7) *messages.Envelope {
	t.Helper()
	data, err := json.Marshal(messages.NewWorkspaceSettingsCut(ws, admins, []messages.SettingCut{
		{Key: "chats.enabled", Title: "Chats", Kind: "bool", Before: "true", After: "false"},
		{Key: "chats.group.max_members", Title: "Group size", Kind: "int", Before: "40", After: "20"},
	}))
	require.NoError(t, err)
	return &messages.Envelope{Type: messages.TypeWorkspaceSettingsCut, Data: data}
}

func Test_HandleWorkspaceSettingsCut_MailsEachAdmin(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceSettingsCut)

	wsID, a1, a2 := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	m.workspaces.On("Get", mock.Anything, wsID, mock.Anything).Return(newMockWorkspace(t, wsID), nil).Once()
	for _, admin := range []types.IDV7{a1, a2} {
		m.users.On("Get", mock.Anything, admin, mock.Anything).Return(newMockUser(t, admin), nil).Once()
		m.mailing.On("NewMail", mock.Anything, mock.MatchedBy(func(msg *mailing.Message) bool {
			facts := make([]string, 0, len(msg.Data.Facts))
			for _, f := range msg.Data.Facts {
				facts = append(facts, f.Label+": "+f.Value)
			}
			lines := strings.Join(facts, "\n")
			return msg.Recipient == admin && strings.Contains(lines, "Chats: on, now off") &&
				strings.Contains(lines, "Group size: 40, now 20")
		}), mock.Anything).Return(types.NewIDV7Random(), nil).Once()
	}

	require.NoError(t, handler(t.Context(), nil, newWorkspaceSettingsCutEnvelope(t, wsID, []types.IDV7{a1, a2})))
}

func Test_HandleWorkspaceSettingsCut_NoAdmins(t *testing.T) {
	m := getInstance(t)
	handler := captureHandler(t, m, messages.TypeWorkspaceSettingsCut)

	m.mailing.On("Enabled", mock.Anything).Return(true).Once()
	err := handler(t.Context(), nil, newWorkspaceSettingsCutEnvelope(t, types.NewIDV7Random(), nil))
	assert.NoError(t, err)
}
