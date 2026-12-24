package callcontrol

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// The heartbeat of a WebSocket, the same at both ends.
const (
	// PingInterval is how often each end pings the other.
	PingInterval = 10 * time.Second
	// Silence is how long an end waits for anything before it closes.
	Silence = 30 * time.Second
	// writeTimeout caps the sending of a message.
	writeTimeout = 10 * time.Second
	// closeWait is how long the other end has to take the close code.
	closeWait = time.Second
)

// Conn carries messages between a node and the API. One goroutine reads, one
// writes; any may close.
type Conn interface {
	// Read waits for a message. It fails with a [CloseError] once the other
	// end closed.
	Read() (Message, error)
	Write(m Message) error
	// Close tells the other end why; only the first call counts.
	Close(code int, reason string)
}

// CloseError tells that a connection is closed, and why.
type CloseError struct {
	Code   int
	Reason string
}

// Error implements [error].
func (e CloseError) Error() string {
	return fmt.Sprintf("control channel closed: %d %s", e.Code, e.Reason)
}

// socket is a [Conn] on a WebSocket.
type socket struct {
	conn    *websocket.Conn
	silence time.Duration
	done    chan struct{}
	once    sync.Once
}

// NewSocket carries the protocol on a WebSocket just opened, pinging it every
// interval, and closing it after a silence.
func NewSocket(conn *websocket.Conn, interval, silence time.Duration) Conn {
	s := &socket{conn: conn, silence: silence, done: make(chan struct{})}
	conn.SetReadLimit(MaxMessageSize)
	conn.SetPongHandler(func(string) error { return s.alive() })
	conn.SetPingHandler(func(data string) error {
		if err := s.alive(); err != nil {
			return err
		}
		err := conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(writeTimeout))
		if errors.Is(err, websocket.ErrCloseSent) {
			return nil
		}
		return err
	})
	_ = s.alive()
	go s.ping(interval)
	return s
}

// Read implements [Conn].
func (s *socket) Read() (Message, error) {
	kind, raw, err := s.conn.ReadMessage()
	if err != nil {
		s.drop()
		if closed, ok := errors.AsType[*websocket.CloseError](err); ok {
			return Message{}, CloseError{Code: closed.Code, Reason: closed.Text}
		}
		if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
			return Message{}, CloseError{Code: closeAbnormal, Reason: "silent for too long"}
		}
		return Message{}, CloseError{Code: closeAbnormal, Reason: err.Error()}
	}
	_ = s.alive()
	var m Message
	if kind != websocket.TextMessage {
		return m, fmt.Errorf("%w: not a text frame", ErrInvalidMessage)
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("%w: %w", ErrInvalidMessage, err)
	}
	if m.Type == "" || m.ID.Zero() {
		return m, fmt.Errorf("%w: no type or id", ErrInvalidMessage)
	}
	return m, nil
}

// Write implements [Conn].
func (s *socket) Write(m Message) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("failed to encode a %s message: %w", m.Type, err)
	}
	if err = s.conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return fmt.Errorf("failed to send a %s message: %w", m.Type, err)
	}
	if err = s.conn.WriteMessage(websocket.TextMessage, raw); err != nil {
		return fmt.Errorf("failed to send a %s message: %w", m.Type, err)
	}
	return nil
}

// Close implements [Conn]. The socket stays open for a moment, for the other
// end to read the code.
func (s *socket) Close(code int, reason string) {
	s.once.Do(func() {
		close(s.done)
		_ = s.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(code, reason), time.Now().Add(closeWait))
		time.AfterFunc(closeWait, func() { _ = s.conn.Close() })
	})
}

func (s *socket) alive() error {
	return s.conn.SetReadDeadline(time.Now().Add(s.silence))
}

func (s *socket) ping(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			if err := s.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
				return
			}
		}
	}
}

// drop ends a socket that failed.
func (s *socket) drop() {
	s.once.Do(func() { close(s.done) })
	_ = s.conn.Close()
}

// pipe is a [Conn] within a process: what one end writes, the other reads.
type pipe struct {
	in, out *mailbox
}

// Pipe gives the two ends of a connection within a process, for the SFU
// embedded in the API server.
func Pipe() (Conn, Conn) {
	a, b := newMailbox(), newMailbox()
	return &pipe{in: a, out: b}, &pipe{in: b, out: a}
}

// Received is a message read from a connection, or why there is none.
type Received struct {
	Message Message
	Err     error
}

// Receive reads a connection until it fails, or until done and the other end
// closed: the close frames are only seen while reading.
func Receive(conn Conn, done <-chan struct{}) <-chan Received {
	in := make(chan Received)
	go func() {
		for {
			m, err := conn.Read()
			select {
			case in <- Received{Message: m, Err: err}:
			case <-done:
			}
			if err != nil && !errors.Is(err, ErrInvalidMessage) {
				return
			}
		}
	}()
	return in
}

// Read implements [Conn].
func (p *pipe) Read() (Message, error) { return p.in.take() }

// Write implements [Conn].
func (p *pipe) Write(m Message) error { return p.out.put(m) }

// Close implements [Conn].
func (p *pipe) Close(code int, reason string) {
	closed := CloseError{Code: code, Reason: reason}
	p.out.close(closed)
	p.in.close(closed)
}

// mailbox holds the messages of one direction. It never blocks its writer:
// two ends writing to each other would wait forever.
type mailbox struct {
	mu       sync.Mutex
	ready    *sync.Cond
	messages []Message
	closed   *CloseError
}

func newMailbox() *mailbox {
	b := &mailbox{}
	b.ready = sync.NewCond(&b.mu)
	return b
}

func (b *mailbox) put(m Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed != nil {
		return *b.closed
	}
	b.messages = append(b.messages, m)
	b.ready.Signal()
	return nil
}

// take gives the messages left before the reason of the close.
func (b *mailbox) take() (Message, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.messages) == 0 {
		if b.closed != nil {
			return Message{}, *b.closed
		}
		b.ready.Wait()
	}
	m := b.messages[0]
	b.messages = b.messages[1:]
	return m, nil
}

func (b *mailbox) close(reason CloseError) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed == nil {
		b.closed = &reason
	}
	b.ready.Broadcast()
}
