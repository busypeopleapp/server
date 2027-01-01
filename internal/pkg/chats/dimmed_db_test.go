package chats_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/pkg/types"
)

func Test_Dimmed_SQL(t *testing.T) {
	f, _ := newBotDirectMocks(t)
	author := chats.Actor{User: f.bot, Bot: true}
	var live []chats.Message
	f.onEvent = func(msg *messages.ChatEvent) {
		if msg.EventType == chats.EventMessageUpdated {
			var m chats.Message
			require.NoError(t, json.Unmarshal(msg.Data, &m))
			live = append(live, m)
		}
	}
	id := types.NewIDV7Random()
	_, err := f.Send(t.Context(), f.ws, f.withAda, chats.SendParams{ID: id, Body: "Request", Actor: author})
	require.NoError(t, err)
	unread := func() int32 {
		var n int32
		require.NoError(t, f.db.Write().GetConn().QueryRow(t.Context(),
			`SELECT messages_count FROM chats WHERE id = $1`, f.withAda).Scan(&n))
		return n
	}
	count := unread()

	for _, dimmed := range []bool{true, true, false} {
		_, err = f.EditMessage(t.Context(), f.ws, f.withAda, id, chats.EditParams{Dimmed: &dimmed}, author)
		require.NoError(t, err)
	}
	require.Len(t, live, 2, "told once per change")
	assert.JSONEq(t, `{"dimmed":true}`, string(live[0].Payload))
	assert.Equal(t, "Request", live[0].Body)
	assert.Empty(t, live[1].Payload)
	assert.Equal(t, count, unread(), "no new message")

	history, err := f.MessageEdits(t.Context(), f.ws, f.withAda, id, author)
	require.NoError(t, err)
	require.Len(t, history.Edits, 2)
	assert.Empty(t, history.Edits[0].Payload)
	assert.JSONEq(t, `{"dimmed":true}`, string(history.Edits[1].Payload))

	id = types.NewIDV7Random()
	msg, err := f.Send(t.Context(), f.ws, f.withAda,
		chats.SendParams{ID: id, Body: "For your information", Dimmed: true, Actor: author})
	require.NoError(t, err)
	assert.JSONEq(t, `{"dimmed":true}`, string(msg.Payload))
}
