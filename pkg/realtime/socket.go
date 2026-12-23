package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Close codes of a member's socket, beyond the standard ones.
const (
	// CloseSessionEnded closes the socket of a session that ended, its
	// close text the reason: the socket stops ([SessionEndedError]).
	CloseSessionEnded = 4401
	// CloseRemoved closes the socket of a member removed from one of its
	// workspaces, or of a workspace deleted: the socket reconnects with the
	// workspaces left.
	CloseRemoved = 4403
)

// MaxWatches is how many chats a socket watches at most: one more drops
// the oldest, as the server does.
const MaxWatches = 5

// Frame is a frame of the socket, either way.
type Frame struct {
	// ID is the id of the change the frame tells of; empty on the frames
	// that are not caught up on (chat events, presence, typing...).
	ID string `json:"id,omitempty"`
	// Type is the frame's type, such as chat.event or presence.
	Type string `json:"type"`
	// Workspace is the workspace the frame is about, when it is about one.
	Workspace string `json:"workspace,omitempty"`
	// Chat is the chat the frame is about, when it is about one.
	Chat string `json:"chat,omitempty"`
	// Seq is the chat event's sequence number, for a chat.event.
	Seq int64 `json:"seq,omitempty"`
	// Data is the frame's content, which its type tells how to read.
	Data json.RawMessage `json:"data,omitempty"`
}

// eventID matches an event id, a UUIDv7 in lower case: ids in that form
// sort by time.
var eventID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TicketFunc gets a new single-use ticket for the session, from
// POST /realtime/tickets with its token. It returns an error wrapping
// [ErrSessionEnded] when the API refuses the session (401), and one
// wrapping [ErrNoRealtime] when the server runs without realtime (501):
// the socket stops on those, and tries again on any other.
type TicketFunc func(ctx context.Context) (string, error)

// Socket keeps a member's realtime socket open (see the package's
// documentation). Set its handlers, then call [Socket.Run].
type Socket struct {
	url    *url.URL
	ticket TicketFunc
	opts   options

	mtx          sync.Mutex
	conn         *websocket.Conn
	watches      []watch
	documents    []editing
	idle         bool
	running      bool
	lastEventID  string
	onFrame      func(context.Context, Frame)
	onConnect    func(ctx context.Context, reconnected bool)
	onReady      func(ctx context.Context, r Ready)
	onDisconnect func(err error, retryIn time.Duration)

	// writeMtx serializes the writes of frames: one writer at a time.
	writeMtx sync.Mutex
}

// New makes the socket of the API at apiURL (such as
// https://api.example.com), which gets its tickets with ticket.
func New(apiURL string, ticket TicketFunc, opts ...Option) (*Socket, error) {
	if ticket == nil {
		return nil, errors.New("a ticket function is required")
	}
	u, err := url.Parse(apiURL)
	if err != nil {
		return nil, fmt.Errorf("failed to read the API URL: %w", err)
	}
	switch u.Scheme {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		u.Scheme = "ws"
	default:
		return nil, fmt.Errorf("the API URL %q is not an http(s) URL", apiURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("the API URL %q has no host", apiURL)
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/realtime"
	u.RawQuery, u.Fragment = "", ""
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	if o.lastEventID != "" && !eventID.MatchString(o.lastEventID) {
		return nil, fmt.Errorf("the last event id %q is not an event id", o.lastEventID)
	}
	return &Socket{url: u, ticket: ticket, opts: o, lastEventID: o.lastEventID}, nil
}

// OnFrame sets what handles the server's frames, one at a time, in the
// order they came. A slow handler holds the next frames: past 256 waiting ([WithQueueSize]),
// the socket stops reading, and the server closes it as too slow (it then
// reconnects).
func (s *Socket) OnFrame(fn func(ctx context.Context, f Frame)) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.onFrame = fn
}

// OnConnect sets what runs on each connection, before its frames:
// reconnected is false on the first, true on the next ones. The changes
// missed are sent again ([Socket.OnReady]), except the chats' events: read
// those back through the API.
func (s *Socket) OnConnect(fn func(ctx context.Context, reconnected bool)) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.onConnect = fn
}

// OnReady sets what runs on each connection once the changes missed were
// handled ([Socket.OnFrame]), before the live ones. With [Ready.Gap], some
// are missing: read back through the API what the app shows.
func (s *Socket) OnReady(fn func(ctx context.Context, r Ready)) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.onReady = fn
}

// LastEventID is the cursor the next connection catches up from: the last
// change handled. Empty before the first realtime.ready frame. An app
// stores it, for the user signed in, to catch up when it starts again
// ([WithLastEventID]).
func (s *Socket) LastEventID() string {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.lastEventID
}

// OnDisconnect sets what runs when a connection drops or fails, with why
// and when the next attempt is; not when the socket stops.
func (s *Socket) OnDisconnect(fn func(err error, retryIn time.Duration)) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.onDisconnect = fn
}

// Run keeps the socket open until ctx ends, returning its error; or until
// the session ends ([SessionEndedError], or the [TicketFunc]'s error
// wrapping [ErrSessionEnded]) or the server runs without realtime
// ([ErrNoRealtime]).
func (s *Socket) Run(ctx context.Context) error {
	s.mtx.Lock()
	if s.running {
		s.mtx.Unlock()
		return ErrRunning
	}
	s.running = true
	s.mtx.Unlock()
	defer func() {
		s.mtx.Lock()
		s.running = false
		s.mtx.Unlock()
	}()

	attempt, opened := 0, false
	for {
		info, err := s.connect(ctx, opened)
		opened = opened || info.opened
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if stop := stopError(info, err); stop != nil {
			s.opts.logger.InfoContext(ctx, "realtime socket stopped", "error", stop)
			return stop
		}
		if info.opened && (info.code == CloseRemoved || time.Since(info.openedAt) >= s.opts.backoff.ResetAfter) {
			attempt = 0
		}
		switch {
		case err != nil:
		case info.lost != nil:
			err = info.lost
		default:
			err = fmt.Errorf("realtime socket closed (%d %s)", info.code, info.text)
		}
		delay := s.delay(err, attempt)
		attempt++
		s.opts.logger.InfoContext(ctx, "realtime socket lost, reconnecting", "error", err, "in", delay)
		if fn := s.disconnectHandler(); fn != nil {
			fn(err, delay)
		}
		if sleep(ctx, delay) != nil {
			return ctx.Err()
		}
	}
}

// Connected tells whether a socket is open.
func (s *Socket) Connected() bool {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.conn != nil
}

// Send sends a frame to the server, such as presence.heartbeat, typing or
// document.join; [ErrNotConnected] while no socket is open. Follow chats
// with [Socket.Watch] rather than with chat.watch frames, so they are
// followed again after a reconnection.
func (s *Socket) Send(ctx context.Context, f Frame) error {
	s.mtx.Lock()
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil {
		return ErrNotConnected
	}
	return s.write(ctx, conn, f)
}

// Watch follows a chat the user is not a member of (a public channel's
// preview), now if the socket is open, and on each connection: its
// chat.event frames come like a member's. Past [MaxWatches], the oldest
// is dropped. The error is the frame's, when the socket is open.
func (s *Socket) Watch(ctx context.Context, workspace, chat string) error {
	w := watch{workspace: workspace, chat: chat}
	s.mtx.Lock()
	s.watches = append(removeWatch(s.watches, w), w)
	if len(s.watches) > MaxWatches {
		s.watches = s.watches[len(s.watches)-MaxWatches:]
	}
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil {
		return nil
	}
	return s.write(ctx, conn, w.frame(FrameChatWatch))
}

// SetIdle tells the server whether the user is idle here (no input for a
// while, the screen locked, the app in the background): once idle on all
// their devices, they read as away on their own (a presence frame with
// Auto), and online again as soon as one is active. A socket is active
// until it says otherwise; the state is kept and sent again on each
// connection. A status the user chose always wins.
func (s *Socket) SetIdle(ctx context.Context, idle bool) error {
	s.mtx.Lock()
	s.idle = idle
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil {
		return nil
	}
	return s.write(ctx, conn, idleFrame(idle))
}

// Unwatch stops following a chat.
func (s *Socket) Unwatch(ctx context.Context, workspace, chat string) error {
	w := watch{workspace: workspace, chat: chat}
	s.mtx.Lock()
	s.watches = removeWatch(s.watches, w)
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil {
		return nil
	}
	return s.write(ctx, conn, w.frame(FrameChatUnwatch))
}

// JoinDocument opens a document for co-editing: the socket joins its
// editors (document.join) now if it is open, and on each connection, and
// keeps it among them by sending its awareness again every 30 s
// ([WithKeepalive]; the server drops an editor silent for 45 s). clientID tells this editor
// apart from the user's others (the ProseMirror collab client id); state
// is its cursor and selection, nil for none yet. Its frames come to
// [Socket.OnFrame]: document.editors, the others' document.awareness, and
// document.steps, whose steps are read through the API. The error is the
// frame's, when the socket is open.
func (s *Socket) JoinDocument(ctx context.Context, workspace, document, clientID string, state json.RawMessage) error {
	e := editing{workspace: workspace, document: document, clientID: clientID, state: state}
	s.mtx.Lock()
	s.documents = append(removeEditing(s.documents, e), e)
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil {
		return nil
	}
	return s.write(ctx, conn, e.frame(FrameDocumentJoin))
}

// SetAwareness sends the cursor and selection of a document joined with
// [Socket.JoinDocument] (document.awareness), and keeps it for the next
// keepalives and connections. A document not joined is joined.
func (s *Socket) SetAwareness(ctx context.Context, workspace, document, clientID string, state json.RawMessage) error {
	e := editing{workspace: workspace, document: document, clientID: clientID, state: state}
	s.mtx.Lock()
	s.documents = append(removeEditing(s.documents, e), e)
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil {
		return nil
	}
	return s.write(ctx, conn, e.frame(FrameDocumentAwareness))
}

// LeaveDocument closes a document joined with [Socket.JoinDocument]: the
// socket leaves its editors (document.leave) and stops keeping it.
func (s *Socket) LeaveDocument(ctx context.Context, workspace, document string) error {
	s.mtx.Lock()
	var left *editing
	for _, e := range s.documents {
		if e.workspace == workspace && e.document == document {
			left = &e
		}
	}
	s.documents = removeEditing(s.documents, editing{workspace: workspace, document: document})
	conn := s.conn
	s.mtx.Unlock()
	if conn == nil || left == nil {
		return nil
	}
	return s.write(ctx, conn, left.frame(FrameDocumentLeave))
}

// watch is a chat the socket follows.
type watch struct {
	workspace string
	chat      string
}

func (w watch) frame(typ string) Frame {
	return Frame{Type: typ, Workspace: w.workspace, Chat: w.chat}
}

// editing is a document the socket co-edits.
type editing struct {
	workspace string
	document  string
	clientID  string
	state     json.RawMessage
}

// editingData is the data of a co-editing frame.
type editingData struct {
	Document string          `json:"document"`
	ClientID string          `json:"client_id"`
	State    json.RawMessage `json:"state,omitempty"`
}

func (e editing) frame(typ string) Frame {
	data, _ := json.Marshal(editingData{Document: e.document, ClientID: e.clientID, State: e.state})
	return Frame{Type: typ, Workspace: e.workspace, Data: data}
}

// closeInfo is how a connection ended.
type closeInfo struct {
	// opened tells the socket opened.
	opened   bool
	openedAt time.Time
	// code and text are the close code and text; 0 when the connection
	// failed otherwise.
	code int
	text string
	// lost is why the connection was lost without a close frame.
	lost error
}

// item is what the reader hands the handlers, in order: a connection, or
// a frame.
type item struct {
	connected bool
	frame     Frame
}

// connect opens a socket and reads it until it closes.
func (s *Socket) connect(ctx context.Context, reconnected bool) (closeInfo, error) {
	ticket, err := s.ticket(ctx)
	if err != nil {
		return closeInfo{}, fmt.Errorf("failed to get a realtime ticket: %w", err)
	}
	u := *s.url
	query := url.Values{"ticket": {ticket}}
	if last := s.LastEventID(); last != "" {
		query.Set("last_event_id", last)
	}
	u.RawQuery = query.Encode()
	// The handshake does not end with ctx once the connection is open:
	// closing it does.
	var stopClosing func() bool
	dialer := websocket.Dialer{
		HandshakeTimeout: s.opts.handshakeTimeout,
		Proxy:            http.ProxyFromEnvironment,
		NetDialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			c, dialErr := (&net.Dialer{}).DialContext(dctx, network, addr)
			if dialErr == nil {
				stopClosing = context.AfterFunc(ctx, func() { _ = c.Close() })
			}
			return c, dialErr
		},
	}
	if t, ok := s.opts.http.Transport.(*http.Transport); ok && t.TLSClientConfig != nil {
		dialer.TLSClientConfig = t.TLSClientConfig.Clone()
	}
	conn, resp, err := dialer.DialContext(ctx, u.String(), s.opts.header.Clone())
	if stopClosing != nil {
		stopClosing()
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		if resp != nil {
			return closeInfo{}, statusError(resp.StatusCode)
		}
		return closeInfo{}, fmt.Errorf("failed to open the realtime socket: %w", err)
	}
	return s.read(ctx, conn, reconnected), nil
}

// read reads a socket until it closes, handing its frames to a goroutine
// that handles them in order.
func (s *Socket) read(ctx context.Context, conn *websocket.Conn, reconnected bool) closeInfo {
	info := closeInfo{opened: true, openedAt: time.Now()}
	s.opts.logger.InfoContext(ctx, "realtime socket open", "reconnected", reconnected)
	conn.SetReadLimit(s.opts.maxFrame)
	_ = conn.SetReadDeadline(time.Now().Add(s.opts.readTimeout))
	conn.SetPingHandler(func(data string) error {
		_ = conn.SetReadDeadline(time.Now().Add(s.opts.readTimeout))
		return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(s.opts.writeTimeout))
	})

	items := make(chan item, s.opts.queueSize)
	handled := make(chan struct{})
	go func() {
		defer close(handled)
		s.handle(ctx, items, reconnected)
	}()
	stop, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		s.keep(ctx, conn, stop)
	}()

	s.mtx.Lock()
	s.conn = conn
	s.mtx.Unlock()
	items <- item{connected: true}
	s.resend(ctx, conn)

	var err error
	for {
		var data []byte
		if _, data, err = conn.ReadMessage(); err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(s.opts.readTimeout))
		var f Frame
		if json.Unmarshal(data, &f) != nil || f.Type == "" {
			continue
		}
		items <- item{frame: f}
	}
	s.mtx.Lock()
	s.conn = nil
	s.mtx.Unlock()
	close(stop)
	<-closed
	_ = conn.Close()
	close(items)
	<-handled
	if ce, ok := errors.AsType[*websocket.CloseError](err); ok {
		info.code, info.text = ce.Code, ce.Text
	} else {
		info.lost = fmt.Errorf("realtime socket lost: %w", err)
	}
	return info
}

// keep sends the awareness of the documents joined every keepalive until
// stop, and closes the socket when ctx ends.
func (s *Socket) keep(ctx context.Context, conn *websocket.Conn, stop <-chan struct{}) {
	ticker := time.NewTicker(s.opts.keepalive)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(s.opts.writeTimeout))
			_ = conn.Close()
			return
		case <-ticker.C:
			s.mtx.Lock()
			documents := append([]editing(nil), s.documents...)
			s.mtx.Unlock()
			for _, e := range documents {
				if s.write(ctx, conn, e.frame(FrameDocumentAwareness)) != nil {
					break
				}
			}
		}
	}
}

// resend says idle when the user is, and follows the chats watched and
// joins the documents co-edited again, on a new connection.
func (s *Socket) resend(ctx context.Context, conn *websocket.Conn) {
	s.mtx.Lock()
	frames := make([]Frame, 0, 1+len(s.watches)+len(s.documents))
	// A new socket is active: only idle needs saying.
	if s.idle {
		frames = append(frames, idleFrame(true))
	}
	for _, w := range s.watches {
		frames = append(frames, w.frame(FrameChatWatch))
	}
	for _, e := range s.documents {
		frames = append(frames, e.frame(FrameDocumentJoin))
	}
	s.mtx.Unlock()
	for _, f := range frames {
		if s.write(ctx, conn, f) != nil {
			return
		}
	}
}

// handle runs the handlers on the items of a connection, in order.
func (s *Socket) handle(ctx context.Context, items <-chan item, reconnected bool) {
	gap, ready := false, false
	for it := range items {
		s.mtx.Lock()
		onConnect, onFrame := s.onConnect, s.onFrame
		s.mtx.Unlock()
		switch {
		case it.connected:
			if onConnect != nil {
				onConnect(ctx, reconnected)
			}
		case it.frame.Type == FrameGap:
			gap = true
		case it.frame.Type == FrameReady:
			ready = s.handleReady(ctx, it.frame, gap) || ready
		default:
			if onFrame != nil {
				onFrame(ctx, it.frame)
			}
			// Before the ready frame, a connection lost starts the
			// catch-up over.
			if ready {
				s.advance(it.frame.ID)
			}
		}
	}
}

// handleReady runs the ready handler, then keeps the server's cursor. False
// when the frame can't be read.
func (s *Socket) handleReady(ctx context.Context, f Frame, gap bool) bool {
	r := Ready{}
	if f.decode(FrameReady, &r) != nil || !eventID.MatchString(r.LastEventID) {
		return false
	}
	r.Gap = gap
	s.mtx.Lock()
	onReady := s.onReady
	s.mtx.Unlock()
	if onReady != nil {
		onReady(ctx, r)
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.lastEventID = r.LastEventID
	return true
}

// advance moves the cursor to a change handled, never back: ids sort by
// time, but may come slightly out of order.
func (s *Socket) advance(id string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if id > s.lastEventID && eventID.MatchString(id) {
		s.lastEventID = id
	}
}

// write writes a frame, within ctx's deadline or the write timeout, the
// sooner.
func (s *Socket) write(ctx context.Context, conn *websocket.Conn, f Frame) error {
	data, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("failed to encode the frame: %w", err)
	}
	deadline := time.Now().Add(s.opts.writeTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	s.writeMtx.Lock()
	defer s.writeMtx.Unlock()
	_ = conn.SetWriteDeadline(deadline)
	if err = conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return fmt.Errorf("failed to send the frame: %w", err)
	}
	return nil
}

func (s *Socket) disconnectHandler() func(error, time.Duration) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	return s.onDisconnect
}

// delay is the wait before the next attempt, after err.
func (s *Socket) delay(err error, attempt int) time.Duration {
	b := s.opts.backoff
	policy := [2]time.Duration{b.First, b.Longest}
	if errors.Is(err, ErrOriginRefused) {
		factor := int64(b.SlowFactor)
		policy = [2]time.Duration{
			time.Duration(int64(policy[0]) * factor),
			time.Duration(int64(policy[1]) * factor),
		}
	}
	return backoff(policy, attempt)
}

// idleFrame is the frame telling the user is idle, or active.
func idleFrame(idle bool) Frame {
	if idle {
		return Frame{Type: FrameIdle}
	}
	return Frame{Type: FrameActive}
}

// stopError is the error Run stops with after a connection, nil to go on.
func stopError(info closeInfo, err error) error {
	switch {
	case info.code == CloseSessionEnded:
		return &SessionEndedError{Reason: info.text}
	case errors.Is(err, ErrSessionEnded), errors.Is(err, ErrNoRealtime):
		return err
	}
	return nil
}

// statusError is the error of a socket refused with an HTTP status.
func statusError(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrTicketRefused
	case http.StatusForbidden:
		return ErrOriginRefused
	case http.StatusNotImplemented:
		return ErrNoRealtime
	}
	return fmt.Errorf("the realtime socket was refused: HTTP %d", status)
}

// removeWatch removes a chat from watches.
func removeWatch(watches []watch, w watch) []watch {
	out := watches[:0:0]
	for _, x := range watches {
		if x != w {
			out = append(out, x)
		}
	}
	return out
}

// removeEditing removes a document from documents.
func removeEditing(documents []editing, e editing) []editing {
	out := documents[:0:0]
	for _, x := range documents {
		if x.workspace != e.workspace || x.document != e.document {
			out = append(out, x)
		}
	}
	return out
}

// backoff is the delay before an attempt: doubling from the policy's
// first delay up to its longest, give or take 20%.
func backoff(policy [2]time.Duration, attempt int) time.Duration {
	d := policy[0]
	for range min(attempt, 20) {
		d *= 2
		if d >= policy[1] {
			d = policy[1]
			break
		}
	}
	jitter := 0.8 + 0.4*rand.Float64() //nolint:gosec // G404: a jitter, not a secret
	return time.Duration(float64(d) * jitter)
}

// sleep waits d, or less when ctx ends (its error then).
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
