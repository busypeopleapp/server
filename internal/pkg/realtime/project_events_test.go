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

func TestInstance_ProjectEvents(t *testing.T) {
	user, ws, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectEvent, mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	event := func(recipients ...types.IDV7) *messages.Envelope {
		env, err := messages.NewEnvelope(broker.ChannelProjects.String(),
			messages.NewProjectEvent(ws, project, "task.updated", []byte(`{"id":"x"}`), recipients), types.NullIDV7{})
		require.NoError(t, err)
		return env
	}

	// A private project's event for someone else does not reach the socket;
	// the public one sent next does, and is the first frame read.
	require.NoError(t, deliver(t.Context(), nil, event(types.NewIDV7Random())))
	require.NoError(t, deliver(t.Context(), nil, event()))
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameProjectEvent, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	var data struct {
		Type    string          `json:"type"`
		Project string          `json:"project"`
		Data    json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, "task.updated", data.Type)
	assert.Equal(t, project.String(), data.Project)
	assert.JSONEq(t, `{"id":"x"}`, string(data.Data))

	// A private project's event for this user reaches it.
	require.NoError(t, deliver(t.Context(), nil, event(user)))
	assert.Equal(t, realtime.FrameProjectEvent, readFrame(t, conn).Type)
}
