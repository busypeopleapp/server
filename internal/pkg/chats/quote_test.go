package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Quote(t *testing.T) {
	ws, chat, user, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	channel := testChat{ws: ws, id: chat, kind: repository.ChatKindChannel, visibility: repository.ChatVisibilityClosed,
		name: "ops"}

	t.Run("a member reads it", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: chat, author: &user, body: "Ship it"}.rows(m.read))
		expectGet(m, channel, user, repository.ChatMemberRoleMember, 3)

		msg, c, err := i.Quote(t.Context(), ws, id, chats.Actor{User: user})
		require.NoError(t, err)
		assert.Equal(t, "Ship it", msg.Body)
		assert.Equal(t, "ops", c.Name)
	})

	t.Run("not for someone outside a closed channel", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: chat, body: "Ship it"}.rows(m.read))
		expectGet(m, channel, user, "", 3)

		_, _, err := i.Quote(t.Context(), ws, id, chats.Actor{User: user})
		require.ErrorIs(t, err, chats.ErrNoSuchChat)
	})

	t.Run("a deleted message has no content", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).
			WillReturnRows(testMessage{ws: ws, id: id, chat: chat, body: "Oops", deleted: true}.rows(m.read))
		expectGet(m, channel, user, repository.ChatMemberRoleMember, 3)

		msg, _, err := i.Quote(t.Context(), ws, id, chats.Actor{User: user})
		require.NoError(t, err)
		assert.NotNil(t, msg.DeletedAt)
		assert.Empty(t, msg.Body)
	})

	t.Run("an unknown message", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)

		_, _, err := i.Quote(t.Context(), ws, id, chats.Actor{User: user})
		require.ErrorIs(t, err, chats.ErrNoSuchMessage)
	})
}
