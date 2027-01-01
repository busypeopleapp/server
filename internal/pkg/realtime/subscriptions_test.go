package realtime_test

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	stdsync "sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

var errBrokerAway = errors.New("the broker is away")

// subscriptions counts the subscriptions an instance holds on the broker,
// like its driver does, and refuses some.
type subscriptions struct {
	mtx    stdsync.Mutex
	held   map[string]map[broker.Channel]int
	refuse func(channel broker.Channel, key string) bool
}

// recordSubscriptions makes the mocked broker count its subscriptions.
func recordSubscriptions(m *mocks) *subscriptions {
	s := &subscriptions{held: map[string]map[broker.Channel]int{}}
	m.broker.On("Subscribe", mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, channel broker.Channel, key string) error {
			s.mtx.Lock()
			defer s.mtx.Unlock()
			if s.refuse != nil && s.refuse(channel, key) {
				return errBrokerAway
			}
			if s.held[key] == nil {
				s.held[key] = map[broker.Channel]int{}
			}
			s.held[key][channel]++
			return nil
		})
	m.broker.On("Unsubscribe", mock.Anything, mock.Anything, mock.Anything).
		Return(func(_ context.Context, channel broker.Channel, key string) error {
			s.mtx.Lock()
			defer s.mtx.Unlock()
			if s.held[key][channel] > 1 {
				s.held[key][channel]--
				return nil
			}
			delete(s.held[key], channel)
			return nil
		}).Maybe()
	m.redis.On("ZAdd", mock.Anything, mock.Anything, mock.Anything).Return(redis.NewIntResult(0, nil)).Maybe()
	return s
}

// refuseWhen sets the subscriptions the broker refuses, none when nil.
func (s *subscriptions) refuseWhen(fn func(channel broker.Channel, key string) bool) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.refuse = fn
}

// of returns the subscriptions held for a workspace, by channel.
func (s *subscriptions) of(ws types.IDV7) map[broker.Channel]int {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	out := map[broker.Channel]int{}
	maps.Copy(out, s.held[ws.String()])
	return out
}

// subscribedOnce is what an instance holds for a workspace with sockets.
var subscribedOnce = map[broker.Channel]int{
	broker.ChannelChat:          1,
	broker.ChannelProjects:      1,
	broker.ChannelCalendars:     1,
	broker.ChannelDocuments:     1,
	broker.ChannelNotifications: 1,
}

// pipeListener accepts in-memory connections: unlike the network's, they
// work with the fake clock of synctest.
type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  stdsync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.UnixAddr{Name: "pipe", Net: "pipe"} }

// serveInMemory opens a socket of a member of some workspaces, which answers
// pings until the test ends, and returns what Serve did.
func serveInMemory(t *testing.T, i *realtime.Instance, m *mocks, members ...types.IDV7) error {
	t.Helper()
	user := types.NewIDV7Random()
	list := make([]workspaces.Workspace, 0, len(members))
	for _, ws := range members {
		list = append(list, workspaceMock(t, ws))
	}
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).Return(list, nil).Once()

	// Served only once the client is done opening the socket: it fails if the
	// server closes it before.
	opened := make(chan struct{})
	served := make(chan error, 1)
	upgrader := websocket.Upgrader{}
	l := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
	srv := &http.Server{
		ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err == nil {
				<-opened
				if err = i.Serve(context.Background(), conn, user, types.NewIDV7Random(), nil); err != nil {
					_ = conn.Close()
				}
			}
			served <- err
		}),
	}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	dialer := websocket.Dialer{NetDialContext: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		l.conns <- server
		return client, nil
	}}
	conn, resp, err := dialer.Dial("ws://realtime", nil)
	require.NoError(t, err)
	_ = resp.Body.Close()
	t.Cleanup(func() { _ = conn.Close() })
	close(opened)
	go func() {
		for {
			if _, _, errRead := conn.ReadMessage(); errRead != nil {
				return
			}
		}
	}()
	return <-served
}

func TestInstance_Serve_subscriptionRefused(t *testing.T) {
	t.Run("the workspaces of other sockets stay subscribed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			i, m := getInstance(t)
			subs := recordSubscriptions(m)
			refused, shared := types.NewIDV7Random(), types.NewIDV7Random()
			require.NoError(t, serveInMemory(t, i, m, shared))

			subs.refuseWhen(func(_ broker.Channel, key string) bool { return key == refused.String() })
			require.ErrorIs(t, serveInMemory(t, i, m, refused, shared), errBrokerAway)

			time.Sleep(realtime.UnsubscribeGrace + time.Second)
			synctest.Wait()
			require.True(t, i.HasWorkspace(shared), "the first socket is still open")
			assert.Equal(t, subscribedOnce, subs.of(shared))
		})
	})

	t.Run("the next socket of the workspace subscribes to it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			i, m := getInstance(t)
			subs := recordSubscriptions(m)
			ws := types.NewIDV7Random()
			subs.refuseWhen(func(broker.Channel, string) bool { return true })
			require.ErrorIs(t, serveInMemory(t, i, m, ws), errBrokerAway)

			subs.refuseWhen(nil)
			time.Sleep(time.Second)
			require.NoError(t, serveInMemory(t, i, m, ws))
			assert.Equal(t, subscribedOnce, subs.of(ws))
		})
	})

	t.Run("a workspace is subscribed to on every channel, or none", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			i, m := getInstance(t)
			subs := recordSubscriptions(m)
			ws := types.NewIDV7Random()
			subs.refuseWhen(func(channel broker.Channel, _ string) bool { return channel == broker.ChannelCalendars })
			require.ErrorIs(t, serveInMemory(t, i, m, ws), errBrokerAway)
			assert.Empty(t, subs.of(ws))

			subs.refuseWhen(nil)
			require.NoError(t, serveInMemory(t, i, m, ws))
			assert.Equal(t, subscribedOnce, subs.of(ws))
		})
	})
}
