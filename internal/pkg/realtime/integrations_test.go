package realtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// integrationCase is an integration whose socket a test opens.
type integrationCase struct {
	ticket realtime.IntegrationTicket
	// stored is the event the broker says was stored; changed that the
	// integration changed.
	stored  func(context.Context, pgx.Tx, *messages.Envelope) error
	changed func(context.Context, pgx.Tx, *messages.Envelope) error
}

func newIntegrationCase(t *testing.T, i *realtime.Instance, m *mocks) *integrationCase {
	t.Helper()
	c := &integrationCase{ticket: realtime.IntegrationTicket{
		Integration: types.NewIDV7Random(), Workspace: types.NewIDV7Random(), Bot: types.NewIDV7Random(),
		Generation: 1,
	}}
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeIntegrationEventStored,
		mock.Anything).
		Run(func(a mock.Arguments) { c.stored, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeIntegrationChanged,
		mock.Anything).
		Run(func(a mock.Arguments) { c.changed, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	return c
}

func (c *integrationCase) slotsKey() string {
	return prefix + ":integration:" + c.ticket.Integration.String() + ":sockets"
}

// expectSlot expects a socket counted among `open` of the integration's.
func (c *integrationCase) expectSlot(m *mocks, open int64) {
	key := c.slotsKey()
	m.redis.On("ZRemRangeByScore", mock.Anything, key, "-inf", mock.Anything).
		Return(redis.NewIntResult(0, nil)).Once()
	m.redis.On("ZAdd", mock.Anything, key, mock.Anything).Return(redis.NewIntResult(1, nil)).Once()
	m.redis.On("ZCount", mock.Anything, key, "-inf", "+inf").Return(redis.NewIntResult(open, nil)).Once()
	m.redis.On("ZAdd", mock.Anything, key, mock.Anything).Return(redis.NewIntResult(0, nil)).Maybe()
	m.redis.On("ZRem", mock.Anything, key, mock.Anything).Return(redis.NewIntResult(1, nil)).Maybe()
}

// expectSubscribed expects the instance subscribed to the workspace of
// the integration.
func (c *integrationCase) expectSubscribed(m *mocks) {
	ws := c.ticket.Workspace.String()
	for _, ch := range []broker.Channel{
		broker.ChannelChat, broker.ChannelProjects, broker.ChannelCalendars, broker.ChannelDocuments,
		broker.ChannelNotifications,
	} {
		m.broker.On("Subscribe", mock.Anything, ch, ws).Return(nil).Once()
	}
}

// connect opens the integration's socket, catching up from `last` when
// given, and returns its client side once the server registered it.
func (c *integrationCase) connect(t *testing.T, i *realtime.Instance, last *types.IDV7) *websocket.Conn {
	t.Helper()
	served := make(chan struct{})
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		assert.NoError(t, i.ServeIntegration(context.Background(), conn, c.ticket, last))
		close(served)
	}))
	t.Cleanup(srv.Close)

	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	_ = resp.Body.Close()
	t.Cleanup(func() { _ = conn.Close() })
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("the integration's socket was not served")
	}
	return conn
}

// envelope is a broker message about the integration.
func (c *integrationCase) envelope(t *testing.T, msg messages.Message) *messages.Envelope {
	t.Helper()
	env, err := messages.NewEnvelope(broker.ChannelChat.String(), msg, types.NullIDV7{})
	require.NoError(t, err)
	return env
}

// announce runs the broker message saying an event was stored.
func (c *integrationCase) announce(t *testing.T, event types.IDV7) {
	t.Helper()
	require.NoError(t, c.stored(t.Context(), nil, c.envelope(t, &messages.IntegrationEventStored{
		WorkspaceID: c.ticket.Workspace, IntegrationID: c.ticket.Integration, EventID: event,
	})))
}

// change runs the broker message saying the integration changed.
func (c *integrationCase) change(t *testing.T, removed bool) {
	t.Helper()
	require.NoError(t, c.changed(t.Context(), nil, c.envelope(t, &messages.IntegrationChanged{
		WorkspaceID: c.ticket.Workspace, IntegrationID: c.ticket.Integration, Removed: removed,
	})))
}

// event is a stored event.
type event struct {
	id      types.IDV7
	payload string
}

func newEvent(eventType string) event {
	id := types.NewIDV7Random()
	return event{id: id, payload: fmt.Sprintf(`{"id":%q,"type":%q}`, id, eventType)}
}

// expectEventsAfter expects the integration's events after `after` read,
// answering `events`.
func (c *integrationCase) expectEventsAfter(m *mocks, after types.IDV7, events ...event) {
	rows := pgxmock.NewRows([]string{"id", "payload"})
	for _, e := range events {
		rows.AddRow(e.id, []byte(e.payload))
	}
	m.write.ExpectQuery("-- name: SelectIntegrationEventsAfter").
		WithArgs(c.ticket.Integration, after, int32(realtime.IntegrationEventsPage)).WillReturnRows(rows)
}

// expectLast expects the integration's last event read: `last`, or none.
func (c *integrationCase) expectLast(m *mocks, last *types.IDV7) {
	rows := pgxmock.NewRows([]string{"id"})
	if last != nil {
		rows.AddRow(*last)
	}
	m.write.ExpectQuery("-- name: SelectLastIntegrationEventID").WithArgs(c.ticket.Integration).WillReturnRows(rows)
}

// expectExists expects whether an event is still stored read.
func (c *integrationCase) expectExists(m *mocks, id types.IDV7, exists bool) {
	m.write.ExpectQuery("-- name: IntegrationEventExists").WithArgs(c.ticket.Integration, id).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(exists))
}

// readEvent reads an integration.event frame and checks it is `e`.
func readEvent(t *testing.T, conn *websocket.Conn, ws types.IDV7, e event) {
	t.Helper()
	f := readFrame(t, conn)
	require.Equal(t, realtime.FrameIntegrationEvent, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	assert.JSONEq(t, e.payload, string(f.Data))
}

// readReady reads the integration.ready frame and checks it.
func readReady(t *testing.T, conn *websocket.Conn, last *types.IDV7, replayed int) {
	t.Helper()
	f := readFrame(t, conn)
	require.Equal(t, realtime.FrameIntegrationReady, f.Type)
	var data struct {
		LastEventID *types.IDV7 `json:"last_event_id"`
		Replayed    int         `json:"replayed"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, last, data.LastEventID)
	assert.Equal(t, replayed, data.Replayed)
}

// readClose reads until the socket closes and returns its close code.
func readClose(t *testing.T, conn *websocket.Conn) int {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, _, err := conn.ReadMessage()
	var closeErr *websocket.CloseError
	require.ErrorAs(t, err, &closeErr)
	return closeErr.Code
}

func TestInstance_IntegrationSockets(t *testing.T) {
	t.Run("live only: the integration's events, never a member's frames", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		c.expectSlot(m, 1)
		c.expectSubscribed(m)
		before := newEvent("task.created")
		c.expectLast(m, &before.id)
		opened := testhelpers.WatchMetric(t, "bp_realtime_integrations_sockets_open")
		conn := c.connect(t, i, nil)
		opened(1)
		readReady(t, conn, &before.id, 0)

		ws := c.ticket.Workspace
		i.SendToWorkspace(ws, realtime.Frame{Type: realtime.FramePresence, Workspace: &ws})
		i.SendToUsers(ws, []types.IDV7{c.ticket.Bot}, realtime.Frame{Type: realtime.FrameChatEvent})
		assert.False(t, i.HasWorkspace(ws), "no member socket in the workspace")

		live := newEvent("task.updated")
		c.expectEventsAfter(m, before.id, live)
		sent := testhelpers.WatchMetric(t, "bp_realtime_integrations_events_sent_total", "via", "live")
		c.announce(t, live.id)
		// Frames come in order: a member frame would come first.
		readEvent(t, conn, ws, live)
		sent(1)
	})

	t.Run("catch-up, then live without gap or duplicate", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		c.expectSlot(m, 2)
		c.expectSubscribed(m)
		seen, missed1, missed2, live := newEvent("task.created"), newEvent("task.updated"),
			newEvent("task.commented"), newEvent("task.deleted")
		c.expectExists(m, seen.id, true)
		c.expectEventsAfter(m, seen.id, missed1, missed2)
		// Woken while (or after) catching up, it reads after the last
		// event sent: never before, never twice.
		c.expectEventsAfter(m, missed2.id, live)
		replayed := testhelpers.WatchMetric(t, "bp_realtime_integrations_catchups_total", "outcome", "replayed")
		conn := c.connect(t, i, &seen.id)
		c.announce(t, live.id)

		ws := c.ticket.Workspace
		readEvent(t, conn, ws, missed1)
		readEvent(t, conn, ws, missed2)
		readReady(t, conn, &missed2.id, 2)
		readEvent(t, conn, ws, live)
		replayed(1)
	})

	t.Run("a last event id no longer stored sends a gap, then live events", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		c.expectSlot(m, 1)
		c.expectSubscribed(m)
		gone, last := types.NewIDV7Random(), newEvent("task.created")
		c.expectExists(m, gone, false)
		c.expectLast(m, &last.id)
		gap := testhelpers.WatchMetric(t, "bp_realtime_integrations_catchups_total", "outcome", "gap")
		conn := c.connect(t, i, &gone)

		f := readFrame(t, conn)
		require.Equal(t, realtime.FrameIntegrationGap, f.Type)
		assert.JSONEq(t, fmt.Sprintf(`{"last_event_id":%q}`, gone), string(f.Data))
		readReady(t, conn, &last.id, 0)
		gap(1)
	})

	t.Run("a removed integration gets its last events, then its sockets close with 4401", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		i.SetIntegrationChecker(func(_ context.Context, ws, id types.IDV7, generation int32) error {
			assert.Equal(t, c.ticket.Workspace, ws)
			assert.Equal(t, c.ticket.Integration, id)
			assert.Equal(t, int32(1), generation)
			return realtime.ErrIntegrationRevoked
		})
		c.expectSlot(m, 1)
		c.expectSubscribed(m)
		c.expectLast(m, nil)
		conn := c.connect(t, i, nil)
		readReady(t, conn, nil, 0)

		deleted := newEvent("installation.deleted")
		c.expectEventsAfter(m, types.IDV7{}, deleted)
		closed := testhelpers.WatchMetric(t, "bp_realtime_sockets_closed_total", "reason", "integration_revoked")
		c.change(t, true)
		readEvent(t, conn, c.ticket.Workspace, deleted)
		assert.Equal(t, 4401, readClose(t, conn))
		closed(1)
	})

	t.Run("integrations turned off close its sockets with 4403", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		i.SetIntegrationChecker(func(context.Context, types.IDV7, types.IDV7, int32) error {
			return fmt.Errorf("%w: by the workspace", realtime.ErrIntegrationsOff)
		})
		c.expectSlot(m, 1)
		c.expectSubscribed(m)
		c.expectLast(m, nil)
		conn := c.connect(t, i, nil)
		readReady(t, conn, nil, 0)

		c.expectEventsAfter(m, types.IDV7{})
		c.change(t, false)
		assert.Equal(t, 4403, readClose(t, conn))
	})

	t.Run("past the limit, a new socket is closed with 4429", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		c.expectSlot(m, realtime.MaxIntegrationSockets+1)
		refused := testhelpers.WatchMetric(t, "bp_realtime_integrations_sockets_refused_total")
		conn := c.connect(t, i, nil)
		assert.Equal(t, 4429, readClose(t, conn))
		refused(1)
		m.redis.AssertCalled(t, "ZRem", mock.Anything, c.slotsKey(), mock.Anything)
	})

	t.Run("an integration's socket may only ping", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		c.expectSlot(m, 1)
		c.expectSubscribed(m)
		c.expectLast(m, nil)
		conn := c.connect(t, i, nil)
		readReady(t, conn, nil, 0)

		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FramePing}))
		assert.Equal(t, realtime.FramePong, readFrame(t, conn).Type)
		ws := c.ticket.Workspace
		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameChatWatch, Workspace: &ws}))
		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameError, f.Type)
		assert.JSONEq(t, `{"code":"unknown_type"}`, string(f.Data))
	})

	t.Run("a deleted workspace closes its integrations' sockets", func(t *testing.T) {
		i, m := getInstance(t)
		c := newIntegrationCase(t, i, m)
		c.expectSlot(m, 1)
		c.expectSubscribed(m)
		c.expectLast(m, nil)
		conn := c.connect(t, i, nil)
		readReady(t, conn, nil, 0)

		i.DisconnectWorkspace(c.ticket.Workspace, 4403, "workspace deleted")
		assert.Equal(t, 4403, readClose(t, conn))
	})
}
