package callcontrol_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/pkg/types"
)

func deviceLeft() callcontrol.DeviceLeft {
	return callcontrol.DeviceLeft{
		Workspace: types.NewIDV7Random(), Chat: types.NewIDV7Random(), Call: types.NewIDV7Random(),
		User: types.NewIDV7Random(), Device: "web",
	}
}

func TestClient_Hello(t *testing.T) {
	room := callcontrol.Room{
		Workspace: types.NewIDV7Random(), Call: types.NewIDV7Random(),
		Devices: []callcontrol.Device{{User: types.NewIDV7Random(), Device: "web", Guest: true}},
	}
	_, a := connect(t, &node{rooms: []callcontrol.Room{room}}, timings())
	conn, hello := a.accept()
	assert.Equal(t, "1.2.3", hello.Version)
	assert.Equal(t, []string{"192.0.2.1"}, hello.PublicIPs)
	assert.Equal(t, []string{callcontrol.FeatureBots}, hello.Features)
	assert.Equal(t, []callcontrol.Room{room}, hello.Rooms)
	assert.WithinDuration(t, time.Now(), hello.Clock, patience)
	conn.Close(callcontrol.CloseFailure, "")

	_, again := a.accept()
	assert.Equal(t, hello.BootID, again.BootID, "the process is the same")
}

func TestClient_AppliesWhatTheAPISends(t *testing.T) {
	n := &node{}
	_, a := connect(t, n, timings())
	ended := callcontrol.CallEnded{Call: types.NewIDV7Random(), Reason: "ended"}
	gone := callcontrol.DeviceRemoved{
		Call:         types.NewIDV7Random(),
		Guest:        types.NewIDV7Random(),
		Device:       "web",
		IssuedBefore: 5,
	}
	cfg := callcontrol.Config{Node: types.NewIDV7Random(), State: "active", URL: "wss://sfu.example.test/"}
	conn := a.welcome(callcontrol.Welcome{
		Config: cfg, EndedCalls: []callcontrol.CallEnded{ended}, RemovedDevices: []callcontrol.DeviceRemoved{gone},
	})

	next := cfg
	next.State = "draining"
	guest := callcontrol.GuestRemoved{Call: types.NewIDV7Random(), Guest: types.NewIDV7Random(), IssuedBefore: 9}
	for _, m := range []struct {
		kind callcontrol.Type
		data any
	}{
		{callcontrol.TypeConfig, next},
		{callcontrol.TypeCallEnded, ended},
		{callcontrol.TypeGuestRemoved, guest},
		{callcontrol.TypeDeviceRemoved, gone},
		{"from_a_newer_api", nil},
	} {
		id := write(t, conn, m.kind, m.data)
		assert.Equal(t, callcontrol.Ack(id), read(t, conn), m.kind)
	}
	n.do(func() {
		assert.Equal(t, []callcontrol.Config{cfg, next}, n.configs)
		assert.Equal(t, []callcontrol.CallEnded{ended, ended}, n.ended)
		assert.Equal(t, []callcontrol.GuestRemoved{guest}, n.guests)
		assert.Equal(t, []callcontrol.DeviceRemoved{gone, gone}, n.devices)
		n.rooms = []callcontrol.Room{{Workspace: guest.Guest, Call: guest.Call}}
	})

	id := write(t, conn, callcontrol.TypeListRooms, nil)
	rooms, err := callcontrol.Decode[callcontrol.Rooms](read(t, conn))
	require.NoError(t, err)
	assert.Equal(t, []callcontrol.Room{{Workspace: guest.Guest, Call: guest.Call}}, rooms.Rooms)
	assert.Equal(t, callcontrol.Ack(id), read(t, conn))
}

func TestClient_KeepsEventsUntilAcknowledged(t *testing.T) {
	c, a := connect(t, &node{}, timings())
	first, second := deviceLeft(), deviceLeft()
	c.DeviceLeft(first)
	conn := a.welcome(callcontrol.Welcome{})
	c.DeviceLeft(second)

	m1, m2 := read(t, conn), read(t, conn)
	got, err := callcontrol.Decode[callcontrol.DeviceLeft](m1)
	require.NoError(t, err)
	assert.Equal(t, first, got, "an event of before the connection comes after the welcome")
	require.NoError(t, conn.Write(callcontrol.Ack(m1.ID)))
	// An answer proves that the node read the ack.
	write(t, conn, callcontrol.TypeListRooms, nil)
	read(t, conn)
	conn.Close(callcontrol.CloseStopping, "")

	conn = a.welcome(callcontrol.Welcome{})
	assert.Equal(t, m2, read(t, conn), "the event whose ack was lost comes again, with its id")
	room := callcontrol.RoomRef{Workspace: types.NewIDV7Random(), Call: types.NewIDV7Random()}
	c.RoomOpened(room)
	assert.Equal(t, callcontrol.TypeRoomOpened, read(t, conn).Type, "the acknowledged one does not")
	c.RoomClosed(room)
	assert.Equal(t, callcontrol.TypeRoomClosed, read(t, conn).Type)
	c.QuotaReached(callcontrol.QuotaReached{Workspace: room.Workspace, Call: room.Call})
	assert.Equal(t, callcontrol.TypeQuotaReached, read(t, conn).Type)
}

func TestClient_Bots(t *testing.T) {
	n := &node{}
	c, a := connect(t, n, timings())
	assert.False(t, c.Connected())
	gone := callcontrol.BotChanged{Call: types.NewIDV7Random(), Bot: types.NewIDV7Random(), Left: "removed"}
	conn := a.welcome(callcontrol.Welcome{Bots: []callcontrol.BotChanged{gone}})
	assert.True(t, c.Connected())

	answered := callcontrol.BotChanged{
		Call: types.NewIDV7Random(), Bot: types.NewIDV7Random(), Notify: callcontrol.NotifyPerson,
		Answers: []callcontrol.BotAnswer{{User: types.NewIDV7Random(), Guest: true, Number: 2, Accepted: true}},
	}
	id := write(t, conn, callcontrol.TypeBotChanged, answered)
	assert.Equal(t, callcontrol.Ack(id), read(t, conn))
	n.do(func() { assert.Equal(t, []callcontrol.BotChanged{gone, answered}, n.bots) })

	state := callcontrol.BotState{
		Workspace: types.NewIDV7Random(), Call: answered.Call, Bot: answered.Bot, Connected: true, At: 7,
	}
	c.BotState(state)
	m := read(t, conn)
	require.Equal(t, callcontrol.TypeBotState, m.Type)
	gotState, err := callcontrol.Decode[callcontrol.BotState](m)
	require.NoError(t, err)
	assert.Equal(t, state, gotState)

	// A refusal waits for the API when it is away.
	conn.Close(callcontrol.CloseFailure, "")
	assert.Eventually(t, func() bool { return !c.Connected() }, patience, time.Millisecond)
	refused := callcontrol.AudioRefused{
		Workspace: state.Workspace, Call: answered.Call, Bot: answered.Bot, User: types.NewIDV7Random(), Number: 3,
	}
	c.AudioRefused(refused)
	conn = a.welcome(callcontrol.Welcome{})
	for {
		if m = read(t, conn); m.Type == callcontrol.TypeAudioRefused {
			break
		}
		require.Equal(t, callcontrol.TypeBotState, m.Type, "not acknowledged: told again")
	}
	gotRefused, err := callcontrol.Decode[callcontrol.AudioRefused](m)
	require.NoError(t, err)
	assert.Equal(t, refused, gotRefused)
}

func TestClient_DeviceBack(t *testing.T) {
	c, a := connect(t, &node{}, timings())
	back, gone := deviceLeft(), deviceLeft()
	c.DeviceLeft(back)
	c.DeviceLeft(gone)
	c.DeviceBack(back.Call, back.User, back.Device)
	c.DeviceBack(gone.Call, gone.User, "phone")
	got, err := callcontrol.Decode[callcontrol.DeviceLeft](read(t, a.welcome(callcontrol.Welcome{})))
	require.NoError(t, err)
	assert.Equal(t, gone, got)
}

func TestClient_DropsTheOldestEvents(t *testing.T) {
	c, a := connect(t, &node{}, timings())
	events := make([]callcontrol.DeviceLeft, callcontrol.MaxWaiting+2)
	for j := range events {
		events[j] = deviceLeft()
		c.DeviceLeft(events[j])
	}
	conn := a.welcome(callcontrol.Welcome{})
	for _, want := range events[2:] {
		got, err := callcontrol.Decode[callcontrol.DeviceLeft](read(t, conn))
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestClient_Reconnects(t *testing.T) {
	// attempts counts the connections of a node that the API closes at once.
	attempts := func(t *testing.T, tm callcontrol.Timings, end func(callcontrol.Conn) error) int64 {
		t.Helper()
		var n atomic.Int64
		run(t, callcontrol.NewClient(func(context.Context) (callcontrol.Conn, error) {
			n.Add(1)
			mine, theirs := callcontrol.Pipe()
			return mine, end(theirs)
		}, &node{}, callcontrol.Identity{}, tm, zap.NewNop()))
		time.Sleep(100 * time.Millisecond)
		return n.Load()
	}
	closed := func(code int) func(callcontrol.Conn) error {
		return func(conn callcontrol.Conn) error {
			conn.Close(code, "")
			return nil
		}
	}
	for name, code := range map[string]int{
		"revoked": callcontrol.CloseRevoked, "replaced": callcontrol.CloseReplaced, "version": callcontrol.CloseVersion,
	} {
		t.Run(name+" waits for an admin", func(t *testing.T) {
			assert.Equal(t, int64(1), attempts(t, timings(), closed(code)))
		})
	}
	t.Run("an unknown key waits for an admin", func(t *testing.T) {
		assert.Equal(
			t,
			int64(1),
			attempts(t, timings(), func(callcontrol.Conn) error { return callcontrol.ErrKeyRefused }),
		)
	})
	t.Run("a failure is tried again soon", func(t *testing.T) {
		assert.Greater(t, attempts(t, timings(), closed(callcontrol.CloseFailure)), int64(3))
	})
	t.Run("a stopping API instance is left without backoff", func(t *testing.T) {
		tm := timings()
		tm.RetryMin, tm.RetryMax = time.Hour, time.Hour
		assert.Greater(t, attempts(t, tm, closed(callcontrol.CloseStopping)), int64(3))
	})
	t.Run("an API that does not answer is left", func(t *testing.T) {
		tm := timings()
		tm.Welcome = time.Millisecond
		assert.Greater(t, attempts(t, tm, func(callcontrol.Conn) error { return nil }), int64(3))
	})
}

func TestClient_InvalidMessage(t *testing.T) {
	_, a := connect(t, &node{}, timings())
	conn := a.welcome(callcontrol.Welcome{})
	write(t, conn, callcontrol.TypeCallEnded, "not an object")
	_, err := readOrError(t, conn)
	assert.Equal(t, callcontrol.CloseError{Code: callcontrol.CloseInvalid, Reason: "invalid message"}, err)
}
