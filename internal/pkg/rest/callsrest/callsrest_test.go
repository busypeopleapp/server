package callsrest_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/pkg/types"
)

func TestNewCallAccessOutput(t *testing.T) {
	chat, guest := types.NewIDV7Random(), types.NewIDV7Random()
	out := callsrest.NewCallAccessOutput(chats.CallAccess{
		Call: chats.Call{Chat: chat, Participants: []chats.CallParticipant{
			{User: guest, Name: "Cleo", External: true, Device: "web"},
		}},
		SFU:        &chats.SFUAccess{URL: "wss://sfu.test", Token: "t"},
		ICEServers: []chats.ICEServer{{URLs: []string{"stun:stun.test"}}},
	})
	require.NotNil(t, out.Call.Chat)
	assert.Equal(t, chat, *out.Call.Chat)
	assert.Equal(t, []callsrest.CallParticipantOutput{{User: guest, Name: "Cleo", External: true, Device: "web"}},
		out.Call.Participants)
	require.NotNil(t, out.SFU)
	assert.Len(t, out.ICEServers, 1)

	event := callsrest.NewCallOutput(chats.Call{Event: &guest, Occurrence: new(time.Unix(0, 0))})
	assert.Nil(t, event.Chat)
	assert.Equal(t, &guest, event.Event)
	assert.NotNil(t, event.Occurrence)

	redacted := callsrest.NewCallOutput(chats.Call{})
	assert.Nil(t, redacted.Chat)
	assert.NotNil(t, redacted.Participants)
}
