package realtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"busypeople.tech/server/pkg/realtime"
)

// server is a fake realtime endpoint: each connection runs the next of its
// scripts (the last one again past them), after checking the ticket.
type server struct {
	t       *testing.T
	srv     *httptest.Server
	scripts []func(conn *websocket.Conn)
	// status refuses the next connections with it, when set.
	status  atomic.Int32
	conns   atomic.Int32
	tickets chan string
	cursors chan string
	origins chan string
	headers chan http.Header
}

func newServer(t *testing.T, scripts ...func(conn *websocket.Conn)) *server {
	t.Helper()
	return serve(t, httptest.NewServer, scripts)
}

// newTLSServer is newServer over TLS, with a certificate of its own.
func newTLSServer(t *testing.T, scripts ...func(conn *websocket.Conn)) *server {
	t.Helper()
	return serve(t, httptest.NewTLSServer, scripts)
}

func serve(t *testing.T, start func(http.Handler) *httptest.Server, scripts []func(conn *websocket.Conn)) *server {
	t.Helper()
	s := &server{
		t:       t,
		scripts: scripts,
		tickets: make(
			chan string,
			16,
		),
		cursors: make(chan string, 16),
		origins: make(chan string, 16),
		headers: make(chan http.Header, 16),
	}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.srv = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/realtime" {
			http.NotFound(w, r)
			return
		}
		// Not blocking: a client reconnecting in a loop must not hold the
		// handler, which Close waits for.
		select {
		case s.tickets <- r.URL.Query().Get("ticket"):
		default:
		}
		select {
		case s.cursors <- r.URL.Query().Get("last_event_id"):
		default:
		}
		select {
		case s.origins <- r.Header.Get("Origin"):
		default:
		}
		select {
		case s.headers <- r.Header.Clone():
		default:
		}
		if code := s.status.Load(); code != 0 {
			w.WriteHeader(int(code))
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		n := int(s.conns.Add(1)) - 1
		script := s.scripts[min(n, len(s.scripts)-1)]
		script(conn)
		_ = conn.Close()
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// socket makes a socket of the server, with fast backoffs and numbered
// tickets.
func (s *server) socket(opts ...realtime.Option) *realtime.Socket {
	s.t.Helper()
	opts = append(
		[]realtime.Option{
			realtime.WithBackoff(realtime.Backoff{First: 5 * time.Millisecond, Longest: 20 * time.Millisecond}),
		},
		opts...)
	return s.rawSocket(opts...)
}

// rawSocket makes a socket of the server with opts alone, the default
// backoff included.
func (s *server) rawSocket(opts ...realtime.Option) *realtime.Socket {
	s.t.Helper()
	sock, err := newSocket(s.srv.URL, opts...)
	if err != nil {
		s.t.Fatal(err)
	}
	return sock
}

// newSocket makes a socket of the API at base, with numbered tickets.
func newSocket(base string, opts ...realtime.Option) (*realtime.Socket, error) {
	var n atomic.Int32
	ticket := func(context.Context) (string, error) {
		return "t" + strconv.Itoa(int(n.Add(1))), nil
	}
	return realtime.New(base+"/v1/", ticket, opts...)
}

// send writes a frame to the client.
func send(conn *websocket.Conn, f realtime.Frame) {
	data, _ := json.Marshal(f)
	_ = conn.WriteMessage(websocket.TextMessage, data)
}

// closeWith closes the socket with a close code and text.
func closeWith(conn *websocket.Conn, code int, text string) {
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, text),
		time.Now().Add(time.Second))
	// Wait for the client's close, or give up.
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

// readFrame reads the next frame the client sent.
func readFrame(conn *websocket.Conn) (realtime.Frame, error) {
	var f realtime.Frame
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(data, &f)
}

// run runs the socket in the background, giving its result.
func run(t *testing.T, sock *realtime.Socket) (context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done, finished := make(chan error, 1), make(chan struct{})
	go func() {
		defer close(finished)
		done <- sock.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-finished
	})
	return cancel, done
}

func wait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
	var zero T
	return zero
}

func TestNew(t *testing.T) {
	ticket := func(context.Context) (string, error) { return "", nil }
	for _, u := range []string{"ftp://api.example.com", "https://", "::"} {
		if _, err := realtime.New(u, ticket); err == nil {
			t.Errorf("%q: no error", u)
		}
	}
	if _, err := realtime.New("https://api.example.com", nil); err == nil {
		t.Error("no ticket function: no error")
	}
	if _, err := realtime.New("https://api.example.com", ticket, realtime.WithLastEventID("12")); err == nil {
		t.Error("a malformed last event id: no error")
	}
}

func TestSocket_framesInOrderAfterConnect(t *testing.T) {
	s := newServer(t, func(conn *websocket.Conn) {
		for i := range 3 {
			send(conn, realtime.Frame{Type: "chat.event", Workspace: "w", Chat: "c", Seq: int64(i + 1),
				Data: json.RawMessage(`{"n":1}`)})
		}
		_, _, _ = conn.ReadMessage()
	})
	sock := s.socket(realtime.WithHeader("User-Agent", "bp/test"))
	var (
		mtx    sync.Mutex
		events []string
	)
	got := make(chan struct{})
	sock.OnConnect(func(_ context.Context, reconnected bool) {
		mtx.Lock()
		defer mtx.Unlock()
		events = append(events, fmt.Sprintf("connect %v", reconnected))
	})
	sock.OnFrame(func(_ context.Context, f realtime.Frame) {
		mtx.Lock()
		defer mtx.Unlock()
		events = append(events, fmt.Sprintf("%s %s/%s %d %s", f.Type, f.Workspace, f.Chat, f.Seq, f.Data))
		if f.Seq == 3 {
			close(got)
		}
	})
	run(t, sock)
	wait(t, got)
	if ticket := wait(t, s.tickets); ticket != "t1" {
		t.Errorf("ticket %q, want t1", ticket)
	}
	if origin := wait(t, s.origins); origin != "" {
		t.Errorf("origin %q sent, want none", origin)
	}
	mtx.Lock()
	defer mtx.Unlock()
	want := []string{
		"connect false",
		`chat.event w/c 1 {"n":1}`,
		`chat.event w/c 2 {"n":1}`,
		`chat.event w/c 3 {"n":1}`,
	}
	if fmt.Sprint(events) != fmt.Sprint(want) {
		t.Errorf("events %q, want %q", events, want)
	}
}

func TestSocket_catchUp(t *testing.T) {
	const (
		kept    = "0195b6a0-0000-7000-8000-000000000001"
		early   = "0195b6a0-0000-7000-8000-000000000002"
		ready   = "0195b6a0-0000-7000-8000-000000000003"
		live    = "0195b6a0-0000-7000-8000-000000000005"
		late    = "0195b6a0-0000-7000-8000-000000000004"
		renewed = "0195b6a0-0000-7000-8000-000000000006"
	)
	readyFrame := func(id string, replayed int) realtime.Frame {
		return realtime.Frame{Type: realtime.FrameReady,
			Data: json.RawMessage(fmt.Sprintf(`{"last_event_id":%q,"replayed":%d}`, id, replayed))}
	}
	s := newServer(t,
		// Lost during the catch-up: the cursor must not move.
		func(conn *websocket.Conn) { send(conn, realtime.Frame{ID: early, Type: "project.event"}) },
		// A change out of order must not move it back.
		func(conn *websocket.Conn) {
			send(conn, realtime.Frame{ID: early, Type: "project.event"})
			send(conn, readyFrame(ready, 1))
			send(conn, realtime.Frame{ID: live, Type: "project.event"})
			send(conn, realtime.Frame{ID: late, Type: "project.event"})
			send(conn, realtime.Frame{Type: "presence"})
		},
		func(conn *websocket.Conn) {
			send(conn, realtime.Frame{Type: realtime.FrameGap})
			send(conn, readyFrame(renewed, 0))
			_, _, _ = conn.ReadMessage()
		},
	)
	sock := s.socket(realtime.WithLastEventID(kept))
	got := make(chan string, 16)
	sock.OnFrame(func(_ context.Context, f realtime.Frame) { got <- f.Type + f.ID })
	sock.OnReady(func(_ context.Context, r realtime.Ready) {
		got <- fmt.Sprintf("ready %s %d %v", r.LastEventID, r.Replayed, r.Gap)
	})
	run(t, sock)
	for _, want := range []string{
		"project.event" + early,
		"project.event" + early, "ready " + ready + " 1 false", "project.event" + live, "project.event" + late, "presence",
		"ready " + renewed + " 0 true",
	} {
		if v := wait(t, got); v != want {
			t.Fatalf("got %q, want %q", v, want)
		}
	}
	for _, want := range []string{kept, kept, live} {
		if v := wait(t, s.cursors); v != want {
			t.Errorf("last_event_id %q, want %q", v, want)
		}
	}
	// The cursor moves once the handler returned.
	for deadline := time.Now().Add(2 * time.Second); sock.LastEventID() != renewed; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("cursor %q, want %q", sock.LastEventID(), renewed)
		}
	}
}

func TestSocket_reconnectsWithNewTicketAndWatches(t *testing.T) {
	watched := make(chan realtime.Frame, 8)
	s := newServer(t,
		func(conn *websocket.Conn) {
			closeWith(conn, websocket.CloseGoingAway, "")
		},
		func(conn *websocket.Conn) {
			for range 2 {
				f, err := readFrame(conn)
				if err != nil {
					return
				}
				watched <- f
			}
			<-time.After(5 * time.Second)
		},
	)
	sock := s.socket()
	connects := make(chan bool, 4)
	sock.OnConnect(func(_ context.Context, reconnected bool) { connects <- reconnected })
	disconnects := make(chan error, 4)
	sock.OnDisconnect(func(err error, _ time.Duration) { disconnects <- err })
	for _, chat := range []string{"a", "b"} {
		if err := sock.Watch(t.Context(), "w", chat); err != nil {
			t.Fatal(err)
		}
	}
	run(t, sock)

	if wait(t, connects) {
		t.Error("the first connection reads as a reconnection")
	}
	if err := wait(t, disconnects); err == nil {
		t.Error("no disconnection error")
	}
	if !wait(t, connects) {
		t.Error("the second connection does not read as a reconnection")
	}
	wait(t, s.tickets)
	if ticket := wait(t, s.tickets); ticket != "t2" {
		t.Errorf("second ticket %q, want t2", ticket)
	}
	for _, chat := range []string{"a", "b"} {
		f := wait(t, watched)
		if f.Type != "chat.watch" || f.Workspace != "w" || f.Chat != chat {
			t.Errorf("frame %+v, want chat.watch of w/%s", f, chat)
		}
	}
}

func TestSocket_sendAndWatch(t *testing.T) {
	received := make(chan realtime.Frame, 8)
	s := newServer(t, func(conn *websocket.Conn) {
		for {
			f, err := readFrame(conn)
			if err != nil {
				return
			}
			received <- f
		}
	})
	sock := s.socket()
	if err := sock.Send(t.Context(), realtime.Frame{Type: "presence.heartbeat"}); !errors.Is(err,
		realtime.ErrNotConnected) {
		t.Errorf("send before connecting: %v, want ErrNotConnected", err)
	}
	connected := make(chan struct{}, 1)
	sock.OnConnect(func(context.Context, bool) { connected <- struct{}{} })
	run(t, sock)
	wait(t, connected)
	if !sock.Connected() {
		t.Error("not connected")
	}

	if err := sock.Send(t.Context(), realtime.Frame{Type: "typing", Workspace: "w", Chat: "c"}); err != nil {
		t.Fatal(err)
	}
	for i := range realtime.MaxWatches + 1 {
		if err := sock.Watch(t.Context(), "w", strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := sock.Unwatch(t.Context(), "w", "3"); err != nil {
		t.Fatal(err)
	}
	want := []string{"typing w/c"}
	for i := range realtime.MaxWatches + 1 {
		want = append(want, fmt.Sprintf("chat.watch w/%d", i))
	}
	want = append(want, "chat.unwatch w/3")
	for _, w := range want {
		f := wait(t, received)
		if got := fmt.Sprintf("%s %s/%s", f.Type, f.Workspace, f.Chat); got != w {
			t.Errorf("frame %q, want %q", got, w)
		}
	}
}

func TestSocket_stops(t *testing.T) {
	t.Run("the session ended", func(t *testing.T) {
		s := newServer(t, func(conn *websocket.Conn) {
			closeWith(conn, realtime.CloseSessionEnded, "signed_out")
		})
		_, done := run(t, s.socket())
		err := wait(t, done)
		ended, ok := errors.AsType[*realtime.SessionEndedError](err)
		if !ok || ended.Reason != "signed_out" || !errors.Is(err, realtime.ErrSessionEnded) {
			t.Errorf("Run: %v, want the session ended (signed_out)", err)
		}
	})

	t.Run("no realtime on the server", func(t *testing.T) {
		s := newServer(t, func(*websocket.Conn) {})
		s.status.Store(http.StatusNotImplemented)
		_, done := run(t, s.socket())
		if err := wait(t, done); !errors.Is(err, realtime.ErrNoRealtime) {
			t.Errorf("Run: %v, want ErrNoRealtime", err)
		}
	})

	for name, stop := range map[string]error{
		"the API refuses the session": realtime.ErrSessionEnded,
		"the API has no realtime":     realtime.ErrNoRealtime,
	} {
		t.Run(name, func(t *testing.T) {
			sock, err := realtime.New("https://api.example.com", func(context.Context) (string, error) {
				return "", fmt.Errorf("refused: %w", stop)
			})
			if err != nil {
				t.Fatal(err)
			}
			_, done := run(t, sock)
			if got := wait(t, done); !errors.Is(got, stop) {
				t.Errorf("Run: %v, want %v", got, stop)
			}
		})
	}

	t.Run("its context ends", func(t *testing.T) {
		s := newServer(t, func(conn *websocket.Conn) {
			_, _, _ = conn.ReadMessage()
		})
		sock := s.socket()
		connected := make(chan struct{}, 1)
		sock.OnConnect(func(context.Context, bool) { connected <- struct{}{} })
		cancel, done := run(t, sock)
		wait(t, connected)
		cancel()
		if err := wait(t, done); !errors.Is(err, context.Canceled) {
			t.Errorf("Run: %v, want context.Canceled", err)
		}
		if sock.Connected() {
			t.Error("still connected")
		}
	})

	t.Run("once at a time", func(t *testing.T) {
		s := newServer(t, func(conn *websocket.Conn) {
			_, _, _ = conn.ReadMessage()
		})
		sock := s.socket()
		connected := make(chan struct{}, 1)
		sock.OnConnect(func(context.Context, bool) { connected <- struct{}{} })
		run(t, sock)
		wait(t, connected)
		if err := sock.Run(t.Context()); !errors.Is(err, realtime.ErrRunning) {
			t.Errorf("second Run: %v, want ErrRunning", err)
		}
	})
}

func TestSocket_retriesRefusals(t *testing.T) {
	for status, want := range map[int32]error{
		http.StatusUnauthorized: realtime.ErrTicketRefused,
		http.StatusForbidden:    realtime.ErrOriginRefused,
	} {
		t.Run(strconv.Itoa(int(status)), func(t *testing.T) {
			s := newServer(t, func(conn *websocket.Conn) {
				_, _, _ = conn.ReadMessage()
			})
			s.status.Store(status)
			sock := s.socket(
				realtime.WithBackoff(realtime.Backoff{First: time.Millisecond, Longest: 2 * time.Millisecond}),
			)
			disconnects := make(chan error, 8)
			sock.OnDisconnect(func(err error, _ time.Duration) {
				select {
				case disconnects <- err:
				default:
				}
			})
			connected := make(chan struct{}, 1)
			sock.OnConnect(func(context.Context, bool) { connected <- struct{}{} })
			run(t, sock)
			if err := wait(t, disconnects); !errors.Is(err, want) {
				t.Errorf("disconnection: %v, want %v", err, want)
			}
			s.status.Store(0)
			wait(t, connected)
		})
	}
}

func TestSocket_coEditing(t *testing.T) {
	received := make(chan realtime.Frame, 32)
	reader := func(conn *websocket.Conn) {
		for {
			f, err := readFrame(conn)
			if err != nil {
				return
			}
			received <- f
		}
	}
	s := newServer(t,
		func(conn *websocket.Conn) {
			// Reads the join, then drops the connection.
			if f, err := readFrame(conn); err == nil {
				received <- f
			}
		},
		reader,
	)
	sock := s.socket(realtime.WithKeepalive(50 * time.Millisecond))
	if err := sock.JoinDocument(t.Context(), "w", "d", "c1", json.RawMessage(`{"cursor":1}`)); err != nil {
		t.Fatal(err)
	}
	connects := make(chan bool, 4)
	sock.OnConnect(func(_ context.Context, reconnected bool) { connects <- reconnected })
	run(t, sock)

	// The first connection joins.
	expectEditing(t, received, realtime.FrameDocumentJoin, `{"cursor":1}`)
	wait(t, connects)
	// The next one joins again, then keeps the awareness alive.
	if !wait(t, connects) {
		t.Error("the second connection does not read as a reconnection")
	}
	expectEditing(t, received, realtime.FrameDocumentJoin, `{"cursor":1}`)
	expectEditing(t, received, realtime.FrameDocumentAwareness, `{"cursor":1}`)

	if err := sock.SetAwareness(t.Context(), "w", "d", "c1", json.RawMessage(`{"cursor":2}`)); err != nil {
		t.Fatal(err)
	}
	// A keepalive may come before the new awareness: skip them.
	skipUntil(t, received, func(f realtime.Frame) bool { return strings.Contains(string(f.Data), `"cursor":2`) })
	expectEditing(t, received, realtime.FrameDocumentAwareness, `{"cursor":2}`)

	if err := sock.LeaveDocument(t.Context(), "w", "d"); err != nil {
		t.Fatal(err)
	}
	skipUntil(t, received, func(f realtime.Frame) bool { return f.Type == realtime.FrameDocumentLeave })
	// No keepalive once left.
	select {
	case f := <-received:
		t.Errorf("frame %s after leaving", f.Type)
	case <-time.After(200 * time.Millisecond):
	}
}

// expectEditing checks the next frame is a co-editing one of w/d by c1,
// with state.
func expectEditing(t *testing.T, received <-chan realtime.Frame, typ, state string) {
	t.Helper()
	f := wait(t, received)
	var data struct {
		Document string          `json:"document"`
		ClientID string          `json:"client_id"`
		State    json.RawMessage `json:"state"`
	}
	_ = json.Unmarshal(f.Data, &data)
	if f.Type != typ || f.Workspace != "w" || data.Document != "d" || data.ClientID != "c1" ||
		string(data.State) != state {
		t.Errorf("frame %s %s %s, want %s of w/d by c1 with %s", f.Type, f.Workspace, f.Data, typ, state)
	}
}

// skipUntil reads frames until one matches.
func skipUntil(t *testing.T, received <-chan realtime.Frame, match func(realtime.Frame) bool) {
	t.Helper()
	for {
		if match(wait(t, received)) {
			return
		}
	}
}

func TestSocket_idle(t *testing.T) {
	received := make(chan realtime.Frame, 16)
	reader := func(conn *websocket.Conn) {
		for {
			f, err := readFrame(conn)
			if err != nil {
				return
			}
			received <- f
		}
	}
	s := newServer(t,
		func(conn *websocket.Conn) {
			// Reads the idle frame, then drops the connection.
			if f, err := readFrame(conn); err == nil {
				received <- f
			}
		},
		reader,
	)
	sock := s.socket()
	// Idle before the socket is open: said on connecting.
	if err := sock.SetIdle(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	connects := make(chan bool, 4)
	sock.OnConnect(func(_ context.Context, reconnected bool) { connects <- reconnected })
	run(t, sock)

	for range 2 {
		if f := wait(t, received); f.Type != realtime.FrameIdle {
			t.Errorf("frame %s on connecting, want %s", f.Type, realtime.FrameIdle)
		}
	}
	wait(t, connects)
	wait(t, connects)
	// Active again: said at once, and no longer on connecting.
	if err := sock.SetIdle(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if f := wait(t, received); f.Type != realtime.FrameActive {
		t.Errorf("frame %s, want %s", f.Type, realtime.FrameActive)
	}
}
