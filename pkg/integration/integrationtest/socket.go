package integrationtest

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// maxSockets is how many sockets an installation may hold open, as the
// server's MaxIntegrationSockets.
const maxSockets = 5

// fakeSocket is an integration's socket: its frames, and its close, are
// written by one goroutine, in order.
type fakeSocket struct {
	conn   *websocket.Conn
	frames chan socketFrame
	once   sync.Once
	done   chan struct{}
}

// socketFrame is a frame to write, or the close.
type socketFrame struct {
	data   []byte
	close  bool
	code   int
	reason string
}

// Sockets is how many sockets an installation holds open.
func (s *Server) Sockets(installation string) int {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if in := s.installations[installation]; in != nil {
		return len(in.sockets)
	}
	return 0
}

// CloseSockets closes an installation's sockets with a close code, as
// the server does (1001 when it stops, 1011 when a catch-up fails...).
func (s *Server) CloseSockets(installation string, code int) {
	s.mtx.Lock()
	var socks []*fakeSocket
	if in := s.installations[installation]; in != nil {
		socks, in.sockets = in.sockets, nil
	}
	s.mtx.Unlock()
	for _, sock := range socks {
		sock.close(code, "closed by the test")
	}
}

// serveSocket opens an installation's realtime socket: its ticket, the
// catch-up from last_event_id (integration.gap when it is not stored),
// integration.ready, then live events; it answers pings.
func (s *Server) serveSocket(w http.ResponseWriter, r *http.Request) {
	last := r.URL.Query().Get("last_event_id")
	if last != "" && len(last) != 36 {
		writeError(w, http.StatusBadRequest, "BadRequest", "last_event_id must be an event id")
		return
	}
	s.mtx.Lock()
	id, ok := s.tickets[r.URL.Query().Get("ticket")]
	delete(s.tickets, r.URL.Query().Get("ticket"))
	s.mtx.Unlock()
	if !ok {
		writeError(w, http.StatusUnauthorized, "BadAuthentication", "invalid or expired realtime ticket")
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	sock := &fakeSocket{conn: conn, frames: make(chan socketFrame, 1024), done: make(chan struct{})}
	go sock.write()

	s.mtx.Lock()
	in := s.installations[id]
	if in == nil || len(in.sockets) >= maxSockets {
		s.mtx.Unlock()
		sock.close(4429, "too many sockets for this integration")
		return
	}
	// The catch-up and the registration happen under the lock: no event
	// is missed nor sent twice.
	replay, gap := catchUp(in.events, last)
	in.sockets = append(in.sockets, sock)
	var lastID any
	if n := len(in.events); n > 0 {
		lastID = in.events[n-1].id
	}
	s.mtx.Unlock()

	if gap {
		sock.send(frameOf("integration.gap", s.WorkspaceID, mustJSON(map[string]string{"last_event_id": last})))
	}
	for _, e := range replay {
		sock.send(frameOf("integration.event", s.WorkspaceID, e.payload))
	}
	sock.send(frameOf("integration.ready", s.WorkspaceID,
		mustJSON(map[string]any{"last_event_id": lastID, "replayed": len(replay)})))
	s.read(id, sock)
}

// read reads a socket's frames: pings get pongs, anything else an error
// frame. It drops the socket once closed.
func (s *Server) read(installation string, sock *fakeSocket) {
	defer func() {
		s.mtx.Lock()
		if in := s.installations[installation]; in != nil {
			in.sockets = slices.DeleteFunc(in.sockets, func(o *fakeSocket) bool { return o == sock })
		}
		s.mtx.Unlock()
		sock.close(websocket.CloseNormalClosure, "")
	}()
	for {
		_, data, err := sock.conn.ReadMessage()
		if err != nil {
			return
		}
		var f struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(data, &f) != nil {
			sock.send(frameOf("error", s.WorkspaceID, mustJSON(map[string]string{"code": "invalid_frame"})))
			continue
		}
		if f.Type == "ping" {
			sock.send(frameOf("pong", s.WorkspaceID, nil))
			continue
		}
		sock.send(frameOf("error", s.WorkspaceID, mustJSON(map[string]string{"code": "unknown_type"})))
	}
}

// send queues a frame.
func (f *fakeSocket) send(frame []byte) {
	select {
	case f.frames <- socketFrame{data: frame}:
	case <-f.done:
	}
}

// write writes the frames queued, in order, until the close.
func (f *fakeSocket) write() {
	defer close(f.done)
	defer func() { _ = f.conn.Close() }()
	for fr := range f.frames {
		if fr.close {
			_ = f.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(fr.code, fr.reason),
				time.Now().Add(time.Second))
			return
		}
		_ = f.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if f.conn.WriteMessage(websocket.TextMessage, fr.data) != nil {
			return
		}
	}
}

// close closes the socket with a code, once the frames queued are
// written.
func (f *fakeSocket) close(code int, reason string) {
	f.once.Do(func() {
		select {
		case f.frames <- socketFrame{close: true, code: code, reason: reason}:
		case <-f.done:
		}
	})
}

// catchUp is what a socket asking for the events after last gets: the
// events after it, or a gap when it is not stored.
func catchUp(events []storedEvent, last string) ([]storedEvent, bool) {
	if last == "" {
		return nil, false
	}
	i := slices.IndexFunc(events, func(e storedEvent) bool { return e.id == last })
	if i < 0 {
		return nil, true
	}
	return slices.Clone(events[i+1:]), false
}

// frameOf is a realtime frame.
func frameOf(typ, workspace string, data json.RawMessage) []byte {
	f := map[string]any{"type": typ, "workspace": workspace}
	if data != nil {
		f["data"] = data
	}
	return mustJSON(f)
}

// mustJSON encodes v.
func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
