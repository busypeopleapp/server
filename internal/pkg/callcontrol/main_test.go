package callcontrol_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/pkg/types"
)

// patience is how long a test waits for what must happen.
const patience = 5 * time.Second

// node records what the API asked of a node.
type node struct {
	mu      sync.Mutex
	configs []callcontrol.Config
	ended   []callcontrol.CallEnded
	guests  []callcontrol.GuestRemoved
	devices []callcontrol.DeviceRemoved
	rooms   []callcontrol.Room
	bots    []callcontrol.BotChanged
}

func (n *node) Configure(c callcontrol.Config) { n.do(func() { n.configs = append(n.configs, c) }) }

func (n *node) EndCall(e callcontrol.CallEnded) { n.do(func() { n.ended = append(n.ended, e) }) }

func (n *node) RemoveGuest(r callcontrol.GuestRemoved) {
	n.do(func() { n.guests = append(n.guests, r) })
}

func (n *node) RemoveDevice(r callcontrol.DeviceRemoved) {
	n.do(func() { n.devices = append(n.devices, r) })
}

func (n *node) ChangeBot(b callcontrol.BotChanged) {
	n.do(func() { n.bots = append(n.bots, b) })
}

func (n *node) Rooms() []callcontrol.Room {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.rooms
}

func (n *node) Load() callcontrol.Load { return callcontrol.Load{BandwidthOut: 1000, CPU: 12.5} }

func (n *node) do(f func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f()
}

// timings are short delays; load is sent once per connection.
func timings() callcontrol.Timings {
	return callcontrol.Timings{
		RetryMin: time.Millisecond, RetryMax: 4 * time.Millisecond, Restart: time.Millisecond,
		Refused: time.Hour, Welcome: patience, Load: time.Hour,
	}
}

// api is the other end of a client's connections.
type api struct {
	t     testing.TB
	conns chan callcontrol.Conn
}

// connect runs a client whose connections the test answers.
func connect(t testing.TB, handler callcontrol.Handler, tm callcontrol.Timings) (*callcontrol.Client, *api) {
	t.Helper()
	a := &api{t: t, conns: make(chan callcontrol.Conn)}
	dial := func(ctx context.Context) (callcontrol.Conn, error) {
		mine, theirs := callcontrol.Pipe()
		select {
		case a.conns <- theirs:
			return mine, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := callcontrol.NewClient(dial, handler,
		callcontrol.Identity{
			Version: "1.2.3", PublicIPs: []string{"192.0.2.1"}, Features: []string{callcontrol.FeatureBots},
		}, tm, zap.NewNop())
	run(t, c)
	return c, a
}

// run runs a client until the end of the test.
func run(t testing.TB, c *callcontrol.Client) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// accept takes the next connection of the client, with its hello.
func (a *api) accept() (callcontrol.Conn, callcontrol.Hello) {
	a.t.Helper()
	select {
	case conn := <-a.conns:
		m := read(a.t, conn)
		require.Equal(a.t, callcontrol.TypeHello, m.Type)
		hello, err := callcontrol.Decode[callcontrol.Hello](m)
		require.NoError(a.t, err)
		return conn, hello
	case <-time.After(patience):
		require.Fail(a.t, "the node did not connect")
		return nil, callcontrol.Hello{}
	}
}

// welcome accepts a connection up to the first load.
func (a *api) welcome(w callcontrol.Welcome) callcontrol.Conn {
	a.t.Helper()
	conn, _ := a.accept()
	w.Clock = time.Now()
	if w.Config.Node.Zero() {
		w.Config.Node = types.NewIDV7Random()
	}
	id := write(a.t, conn, callcontrol.TypeWelcome, w)
	require.Equal(a.t, callcontrol.Ack(id), read(a.t, conn))
	require.Equal(a.t, callcontrol.TypeLoad, read(a.t, conn).Type)
	return conn
}

func read(t testing.TB, conn callcontrol.Conn) callcontrol.Message {
	t.Helper()
	m, err := readOrError(t, conn)
	require.NoError(t, err)
	return m
}

func readOrError(t testing.TB, conn callcontrol.Conn) (callcontrol.Message, error) {
	t.Helper()
	got := make(chan callcontrol.Received, 1)
	go func() {
		m, err := conn.Read()
		got <- callcontrol.Received{Message: m, Err: err}
	}()
	select {
	case r := <-got:
		return r.Message, r.Err
	case <-time.After(patience):
		require.Fail(t, "nothing came")
		return callcontrol.Message{}, nil
	}
}

func write(t testing.TB, conn callcontrol.Conn, kind callcontrol.Type, data any) types.IDV7 {
	t.Helper()
	m, err := callcontrol.NewMessage(kind, data)
	require.NoError(t, err)
	require.NoError(t, conn.Write(m))
	return m.ID
}
