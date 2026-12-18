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

func TestInstance_ProjectGroupEvents(t *testing.T) {
	user, ws, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectGroupEvent, mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).
		Return(nil).
		Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	event := func(recipients ...types.IDV7) *messages.Envelope {
		env, err := messages.NewEnvelope(broker.ChannelProjects.String(),
			messages.NewProjectGroupEvent(ws, group, "project_group.updated", nil, recipients), types.NullIDV7{})
		require.NoError(t, err)
		return env
	}

	// A private group's event for someone else does not reach the socket;
	// the open one sent next does, and is the first frame read.
	require.NoError(t, deliver(t.Context(), nil, event(types.NewIDV7Random())))
	require.NoError(t, deliver(t.Context(), nil, event()))
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameProjectGroupEvent, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	var data struct {
		Type  string `json:"type"`
		Group string `json:"group"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, "project_group.updated", data.Type)
	assert.Equal(t, group.String(), data.Group)

	// A private group's event for this user reaches it.
	require.NoError(t, deliver(t.Context(), nil, event(user)))
	assert.Equal(t, realtime.FrameProjectGroupEvent, readFrame(t, conn).Type)
}
