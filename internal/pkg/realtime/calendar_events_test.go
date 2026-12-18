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

func TestInstance_CalendarEvents(t *testing.T) {
	user, ws, calendar := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelCalendars, messages.TypeCalendarEvent, mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	env, err := messages.NewEnvelope(broker.ChannelCalendars.String(),
		messages.NewCalendarEvent(ws, calendar, "event.created", []byte(`{"event":"x"}`)), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))

	// Every socket of the workspace gets it: it carries identifiers only.
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameCalendarEvent, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	var data struct {
		Type     string          `json:"type"`
		Calendar string          `json:"calendar"`
		Data     json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, "event.created", data.Type)
	assert.Equal(t, calendar.String(), data.Calendar)
	assert.JSONEq(t, `{"event":"x"}`, string(data.Data))
}
