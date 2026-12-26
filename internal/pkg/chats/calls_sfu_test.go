package chats_test

import (
	"testing"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_HandleCallDeviceLeft(t *testing.T) {
	ws, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	group := testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindGroup,
		visibility: repository.ChatVisibilityClosed}
	envelope := func(t *testing.T, call types.IDV7) *messages.Envelope {
		t.Helper()
		env, err := messages.NewEnvelope(string(broker.ChannelNormal),
			messages.NewCallDeviceLeft(ws, group.id, call, me, "web", false), types.NullIDV7{})
		require.NoError(t, err)
		return env
	}

	t.Run("the lost device leaves, in the handler's transaction", func(t *testing.T) {
		i, m := getInstance(t)
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: group.id, startedBy: me, ring: true}
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectLock(m, group, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
		m.write.ExpectExec("-- name: LeaveChatCall").WithArgs(ws, call.id, me, "web").
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectQuery("-- name: CountChatCallParticipants").WithArgs(ws, call.id).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(1)))
		m.write.ExpectQuery("-- name: SelectChatCallsParticipants").WithArgs(ws, []types.IDV7{call.id}).
			WillReturnRows(participants(m.write, ws, call.id, other))
		expectMessageEvent(m, group, 5, chats.EventCallUpdated, true)
		require.NoError(t, i.HandleCallDeviceLeft(t.Context(), tx, envelope(t, call.id)))
	})

	t.Run("a call gone meanwhile is not retried", func(t *testing.T) {
		i, m := getInstance(t)
		call := testCall{ws: ws, id: types.NewIDV7Random(), chat: types.NewIDV7Random(), startedBy: me}
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectLock(m, group, me, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatCallForUpdate").WithArgs(ws, call.id).WillReturnRows(call.rows(m.write))
		require.NoError(t, i.HandleCallDeviceLeft(t.Context(), tx, envelope(t, call.id)))
	})
}
