package chats_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_OnWorkspaceMemberChanged(t *testing.T) {
	ws, user, peer := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	direct := func(state repository.ChatState) testChat {
		return testChat{ws: ws, id: types.NewIDV7Random(), kind: repository.ChatKindDirect,
			visibility: repository.ChatVisibilityClosed, state: state}
	}

	t.Run("leaving makes the user's direct chats read-only", func(t *testing.T) {
		i, m := getInstance(t)
		a, b := direct(repository.ChatStateClosed), direct(repository.ChatStateClosed)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: CloseUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns).AddRow(a.values()...).AddRow(b.values()...))
		expectDirectMembers(m.write, a, user, peer)
		expectEvent(m, a, 4, chats.EventChatUpdated)
		expectDirectMembers(m.write, b, user, peer)
		expectEvent(m, b, 9, chats.EventChatUpdated)
		m.write.ExpectCommit()
		expectFlush(m, 2)
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, false))
	})

	t.Run("coming back reopens them", func(t *testing.T) {
		i, m := getInstance(t)
		a := direct(repository.ChatStateOpen)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ReopenUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns).AddRow(a.values()...))
		expectDirectMembers(m.write, a, user, peer)
		expectEvent(m, a, 5, chats.EventChatUpdated)
		expectJoinDefault(m, ws, user, false)
		m.write.ExpectCommit()
		expectFlush(m, 1)
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, true))
	})

	t.Run("nothing to change, nothing published", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ReopenUserDirectChats").WithArgs(ws, user).
			WillReturnRows(m.write.NewRows(chatColumns))
		expectJoinDefault(m, ws, user, false)
		m.write.ExpectCommit()
		require.NoError(t, i.OnWorkspaceMemberChanged(t.Context(), ws, user, true))
	})
}
