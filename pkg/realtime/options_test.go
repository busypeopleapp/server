package realtime_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"busypeople.tech/server/pkg/realtime"
)

func TestWithBackoff(t *testing.T) {
	ms := time.Millisecond
	for name, tt := range map[string]struct {
		status  int
		backoff realtime.Backoff
		want    []time.Duration
	}{
		"doubles from First up to Longest": {
			http.StatusServiceUnavailable, realtime.Backoff{First: 10 * ms, Longest: 40 * ms},
			[]time.Duration{10 * ms, 20 * ms, 40 * ms, 40 * ms},
		},
		"raises Longest below First to it": {
			http.StatusServiceUnavailable, realtime.Backoff{First: 20 * ms, Longest: 5 * ms},
			[]time.Duration{20 * ms, 20 * ms, 20 * ms},
		},
		"waits SlowFactor times longer after a refused Origin": {
			http.StatusForbidden, realtime.Backoff{First: 2 * ms, Longest: 4 * ms, SlowFactor: 3},
			[]time.Duration{6 * ms, 12 * ms, 12 * ms},
		},
		"waits 10 times longer after a refused Origin by default": {
			http.StatusForbidden, realtime.Backoff{First: ms, Longest: 2 * ms},
			[]time.Duration{10 * ms, 20 * ms, 20 * ms},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, hold)
			s.status.Store(int32(tt.status))
			sock := s.rawSocket(realtime.WithBackoff(tt.backoff))
			expectDelays(t, retries(t, sock, len(tt.want)), tt.want)
		})
	}

	t.Run("zero fields keep the defaults", func(t *testing.T) {
		s := newServer(t, hold)
		s.status.Store(http.StatusServiceUnavailable)
		sock := s.rawSocket(realtime.WithBackoff(realtime.Backoff{}))
		expectDelays(t, retries(t, sock, 1), []time.Duration{time.Second})
	})

	t.Run("zero fields keep the values set before", func(t *testing.T) {
		s := newServer(t, hold)
		s.status.Store(http.StatusForbidden)
		sock := s.rawSocket(
			realtime.WithBackoff(realtime.Backoff{First: ms, Longest: 2 * ms}),
			realtime.WithBackoff(realtime.Backoff{SlowFactor: 3}),
		)
		expectDelays(t, retries(t, sock, 2), []time.Duration{3 * ms, 6 * ms})
	})

	// Connections stay open 30 ms, then the server goes away.
	goAway := func(conn *websocket.Conn) {
		time.Sleep(30 * ms)
		closeWith(conn, websocket.CloseGoingAway, "")
	}
	t.Run("starts over once a connection stayed open ResetAfter", func(t *testing.T) {
		s := newServer(t, goAway)
		sock := s.rawSocket(
			realtime.WithBackoff(realtime.Backoff{First: 5 * ms, Longest: 40 * ms, ResetAfter: 10 * ms}),
		)
		expectDelays(t, retries(t, sock, 3), []time.Duration{5 * ms, 5 * ms, 5 * ms})
	})
	t.Run("does not start over before ResetAfter", func(t *testing.T) {
		s := newServer(t, goAway)
		sock := s.rawSocket(realtime.WithBackoff(realtime.Backoff{First: 5 * ms, Longest: 40 * ms}))
		expectDelays(t, retries(t, sock, 3), []time.Duration{5 * ms, 10 * ms, 20 * ms})
	})
}

func TestWithReadTimeout(t *testing.T) {
	t.Run("drops a silent server", func(t *testing.T) {
		s := newServer(t, hold)
		sock := s.socket(realtime.WithReadTimeout(50 * time.Millisecond))
		if err := wait(t, disconnects(t, sock)); err == nil {
			t.Error("no disconnection error")
		}
	})
	t.Run("zero is ignored", func(t *testing.T) {
		s := newServer(t, hold)
		expectStaysOpen(t, s.socket(realtime.WithReadTimeout(0)))
	})
}

func TestWithMaxFrameSize(t *testing.T) {
	large := func(conn *websocket.Conn) {
		send(conn, realtime.Frame{Type: "chat.event", Data: json.RawMessage(`"` + strings.Repeat("x", 128) + `"`)})
		_, _, _ = conn.ReadMessage()
	}
	for name, opts := range map[string][]realtime.Option{
		"a larger frame drops the connection": {realtime.WithMaxFrameSize(64)},
		"zero keeps the size set before":      {realtime.WithMaxFrameSize(64), realtime.WithMaxFrameSize(0)},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, large)
			sock := s.socket(opts...)
			frames := make(chan realtime.Frame, 1)
			sock.OnFrame(func(_ context.Context, f realtime.Frame) { frames <- f })
			if err := wait(t, disconnects(t, sock)); err == nil {
				t.Error("no disconnection error")
			}
			select {
			case f := <-frames:
				t.Errorf("frame %s handled", f.Type)
			default:
			}
		})
	}
	t.Run("the default takes it", func(t *testing.T) {
		s := newServer(t, large)
		sock := s.socket()
		frames := make(chan realtime.Frame, 1)
		sock.OnFrame(func(_ context.Context, f realtime.Frame) { frames <- f })
		run(t, sock)
		if f := wait(t, frames); f.Type != "chat.event" {
			t.Errorf("frame %q, want chat.event", f.Type)
		}
	})
}

func TestWithHandshakeTimeout(t *testing.T) {
	for name, opts := range map[string][]realtime.Option{
		"gives up on a server that does not answer": {realtime.WithHandshakeTimeout(50 * time.Millisecond)},
		"zero keeps the timeout set before": {
			realtime.WithHandshakeTimeout(50 * time.Millisecond), realtime.WithHandshakeTimeout(0),
		},
	} {
		t.Run(name, func(t *testing.T) {
			sock := mute(t, opts...)
			if err := wait(t, disconnects(t, sock)); err == nil {
				t.Error("no disconnection error")
			}
		})
	}
	t.Run("the default waits longer, but not past the end of Run", func(t *testing.T) {
		sock := mute(t)
		errs := make(chan error, 1)
		sock.OnDisconnect(func(err error, _ time.Duration) { errs <- err })
		cancel, done := run(t, sock)
		select {
		case err := <-errs:
			t.Errorf("disconnected: %v", err)
		case <-time.After(200 * time.Millisecond):
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v, want context.Canceled", err)
			}
		case <-time.After(time.Second):
			t.Error("Run still waits for the handshake")
		}
	})
}

func TestWithHeader(t *testing.T) {
	s := newServer(t, hold)
	sock := s.socket(
		realtime.WithHeader("User-Agent", "bp/test"),
		realtime.WithHeader("X-Test", "1"),
		realtime.WithHeader("X-Test", "2"),
	)
	run(t, sock)
	header := wait(t, s.headers)
	if got := header.Get("User-Agent"); got != "bp/test" {
		t.Errorf("User-Agent %q, want bp/test", got)
	}
	if got := strings.Join(header.Values("X-Test"), ","); got != "1,2" {
		t.Errorf("X-Test %q, want 1,2", got)
	}
}

func TestWithHTTPClient(t *testing.T) {
	t.Run("trusts its certificates", func(t *testing.T) {
		s := newTLSServer(t, hold)
		sock := s.socket(realtime.WithHTTPClient(s.srv.Client()))
		connects := make(chan bool, 1)
		sock.OnConnect(func(_ context.Context, reconnected bool) { connects <- reconnected })
		run(t, sock)
		wait(t, connects)
	})
	for name, opts := range map[string][]realtime.Option{
		"without it":            nil,
		"nil keeps the default": {realtime.WithHTTPClient(nil)},
	} {
		t.Run(name, func(t *testing.T) {
			s := newTLSServer(t, hold)
			sock := s.socket(opts...)
			err := wait(t, disconnects(t, sock))
			if _, ok := errors.AsType[*tls.CertificateVerificationError](err); !ok {
				t.Errorf("error %v, want a certificate one", err)
			}
		})
	}
}

func TestWithLogger(t *testing.T) {
	var logs lockedBuffer
	s := newServer(t, hold)
	sock := s.socket(realtime.WithLogger(slog.New(slog.NewTextHandler(&logs, nil))), realtime.WithLogger(nil))
	connects := make(chan bool, 1)
	sock.OnConnect(func(_ context.Context, reconnected bool) { connects <- reconnected })
	run(t, sock)
	wait(t, connects)
	if got := logs.String(); !strings.Contains(got, "realtime socket open") {
		t.Errorf("logs %q, want the socket open", got)
	}
}

func TestWithKeepalive(t *testing.T) {
	t.Run("sends the awareness again", func(t *testing.T) {
		received := joined(t, realtime.WithKeepalive(20*time.Millisecond))
		for range 2 {
			expectEditing(t, received, realtime.FrameDocumentAwareness, `{"cursor":1}`)
		}
	})
	t.Run("zero is ignored", func(t *testing.T) {
		received := joined(t, realtime.WithKeepalive(0))
		select {
		case f := <-received:
			t.Errorf("frame %s, want none before the default keepalive", f.Type)
		case <-time.After(150 * time.Millisecond):
		}
	})
}

func TestWithQueueSize(t *testing.T) {
	for name, tt := range map[string]struct {
		size     int
		answered bool
	}{
		"a full queue stops reading":         {1, false},
		"zero keeps the default, 256 frames": {0, true},
	} {
		t.Run(name, func(t *testing.T) {
			pong := make(chan bool, 1)
			s := newServer(t, func(conn *websocket.Conn) {
				for range 3 {
					send(conn, realtime.Frame{Type: "chat.event"})
				}
				select {
				case pong <- pinged(conn):
				default:
				}
			})
			sock := s.socket(realtime.WithQueueSize(tt.size))
			release := make(chan struct{})
			// The handler holds the frames until the end.
			sock.OnFrame(func(ctx context.Context, _ realtime.Frame) {
				select {
				case <-release:
				case <-ctx.Done():
				}
			})
			run(t, sock)
			t.Cleanup(func() { close(release) })
			if got := wait(t, pong); got != tt.answered {
				t.Errorf("ping answered: %v, want %v", got, tt.answered)
			}
		})
	}
}

func TestWithWriteTimeout(t *testing.T) {
	t.Run("gives up on a write that blocks", func(t *testing.T) {
		// The server never reads: the client's writes fill the buffers,
		// then block.
		s := newServer(t, func(*websocket.Conn) { <-t.Context().Done() })
		sock := s.socket(realtime.WithWriteTimeout(50 * time.Millisecond))
		connected(t, sock)
		frame := realtime.Frame{Type: "typing", Data: json.RawMessage(`"` + strings.Repeat("x", 1<<20) + `"`)}
		start := time.Now()
		var err error
		for range 256 {
			if err = sock.Send(t.Context(), frame); err != nil {
				break
			}
		}
		if err == nil {
			t.Fatal("256 MiB sent to a server that does not read")
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("gave up after %v", elapsed)
		}
	})
	t.Run("zero is ignored", func(t *testing.T) {
		s := newServer(t, hold)
		sock := s.socket(realtime.WithWriteTimeout(0))
		connected(t, sock)
		if err := sock.Send(t.Context(), realtime.Frame{Type: "typing"}); err != nil {
			t.Error(err)
		}
	})
}

// hold keeps a connection open until the client closes it.
func hold(conn *websocket.Conn) { _, _, _ = conn.ReadMessage() }

// retries runs sock until it waits n times before connecting again, giving
// those waits.
func retries(t *testing.T, sock *realtime.Socket, n int) []time.Duration {
	t.Helper()
	delays := make(chan time.Duration, n)
	sock.OnDisconnect(func(_ error, retryIn time.Duration) {
		select {
		case delays <- retryIn:
		default:
		}
	})
	cancel, _ := run(t, sock)
	got := make([]time.Duration, n)
	for i := range got {
		got[i] = wait(t, delays)
	}
	cancel()
	return got
}

// expectDelays checks each delay is the one wanted, give or take the 20%
// jitter.
func expectDelays(t *testing.T, got, want []time.Duration) {
	t.Helper()
	for i, d := range got {
		if lo, hi := want[i]*8/10, want[i]*12/10; d < lo || d > hi {
			t.Errorf("delay %d: %v, want %v ± 20%%", i, d, want[i])
		}
	}
}

// disconnects runs sock, giving the errors of its disconnections.
func disconnects(t *testing.T, sock *realtime.Socket) <-chan error {
	t.Helper()
	errs := make(chan error, 1)
	sock.OnDisconnect(func(err error, _ time.Duration) {
		select {
		case errs <- err:
		default:
		}
	})
	run(t, sock)
	return errs
}

// expectStaysOpen checks sock connects, then stays connected a while.
func expectStaysOpen(t *testing.T, sock *realtime.Socket) {
	t.Helper()
	errs := disconnects(t, sock)
	select {
	case err := <-errs:
		t.Errorf("disconnected: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if !sock.Connected() {
		t.Error("not connected")
	}
}

// connected runs sock until it is connected.
func connected(t *testing.T, sock *realtime.Socket) {
	t.Helper()
	connects := make(chan bool, 1)
	sock.OnConnect(func(_ context.Context, reconnected bool) {
		select {
		case connects <- reconnected:
		default:
		}
	})
	run(t, sock)
	wait(t, connects)
}

// mute makes a socket of a server that accepts connections and never
// answers.
func mute(t *testing.T, opts ...realtime.Option) *realtime.Socket {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		mtx   sync.Mutex
		conns []net.Conn
	)
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			mtx.Lock()
			conns = append(conns, conn)
			mtx.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mtx.Lock()
		defer mtx.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	})
	opts = append([]realtime.Option{
		realtime.WithBackoff(realtime.Backoff{First: 5 * time.Millisecond, Longest: 20 * time.Millisecond}),
	}, opts...)
	sock, err := newSocket("http://"+ln.Addr().String(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return sock
}

// joined runs a socket that joined a document, giving the frames the
// server receives after the join.
func joined(t *testing.T, opts ...realtime.Option) <-chan realtime.Frame {
	t.Helper()
	received := make(chan realtime.Frame, 32)
	s := newServer(t, func(conn *websocket.Conn) {
		for {
			f, err := readFrame(conn)
			if err != nil {
				return
			}
			received <- f
		}
	})
	sock := s.socket(opts...)
	if err := sock.JoinDocument(t.Context(), "w", "d", "c1", json.RawMessage(`{"cursor":1}`)); err != nil {
		t.Fatal(err)
	}
	run(t, sock)
	expectEditing(t, received, realtime.FrameDocumentJoin, `{"cursor":1}`)
	return received
}

// pinged pings the client, telling whether it answers within 200 ms.
func pinged(conn *websocket.Conn) bool {
	answered := make(chan struct{}, 1)
	conn.SetPongHandler(func(string) error {
		answered <- struct{}{}
		return nil
	})
	if conn.WriteControl(websocket.PingMessage, []byte("p"), time.Now().Add(time.Second)) != nil {
		return false
	}
	_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	select {
	case <-answered:
		return true
	default:
		return false
	}
}

// lockedBuffer is a buffer safe for concurrent use.
type lockedBuffer struct {
	mtx sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mtx.Lock()
	defer b.mtx.Unlock()
	return b.buf.String()
}
