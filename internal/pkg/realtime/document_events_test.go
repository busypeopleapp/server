package realtime_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_DocumentEvents(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelDocuments, messages.TypeDocumentEvent, mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	env, err := messages.NewEnvelope(broker.ChannelDocuments.String(),
		messages.NewDocumentEvent(ws, "folder.moved", []byte(`{"folder":"f","root":true}`)), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))

	// Every socket of the workspace gets it: it carries identifiers only.
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameDocumentEvent, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	var data struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, "folder.moved", data.Type)
	assert.JSONEq(t, `{"folder":"f","root":true}`, string(data.Data))

	// An event for some members reaches only them: another member's is not
	// sent to this socket, its own is.
	for _, users := range [][]types.IDV7{{types.NewIDV7Random()}, {user}} {
		env, err = messages.NewEnvelope(broker.ChannelDocuments.String(),
			messages.NewUsersDocumentEvent(ws, users, "reminders.changed", []byte(`{"for":"`+users[0].String()+`"}`)),
			types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, deliver(t.Context(), nil, env))
	}
	f = readFrame(t, conn)
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, "reminders.changed", data.Type)
	assert.JSONEq(t, `{"for":"`+user.String()+`"}`, string(data.Data))
}
