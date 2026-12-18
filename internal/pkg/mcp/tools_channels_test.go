package mcp_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

func Test_ReadMessages_ViaApp(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	chatID := types.NewIDV7Random()
	ch := chats.ChatWithMember{ID: chatID, Visibility: repository.ChatVisibilityPublic}
	m.chats.On("RequireReader", mock.Anything, mock.Anything, chatID, mock.Anything).Return(ch, nil).Once()
	m.chats.On("Messages", mock.Anything, mock.Anything, chatID, mock.Anything, mock.Anything).Return([]chats.Message{
		{ID: types.NewIDV7Random(), Chat: chatID, Seq: 1, Kind: repository.ChatMessageKindText, Body: "hi",
			CreatedAt: time.Now()},
		{ID: types.NewIDV7Random(), Chat: chatID, Seq: 2, Kind: repository.ChatMessageKindText, Body: "summary",
			CreatedAt: time.Now(), ViaApp: &viaapp.Mark{Name: "Claude"}},
	}, nil).Once()
	var out mcp.ReadMessagesOutput
	res := call(t, h, "read_messages", map[string]any{"channel": chatID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Messages, 2)
	assert.Empty(t, out.Messages[0].ViaApp)
	assert.Equal(t, "Claude", out.Messages[1].ViaApp)
}
