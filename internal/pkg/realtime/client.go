package realtime

import (
	"encoding/json"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/pkg/types"
)

// Socket timing and limits.
const (
	// WriteWait is the time allowed to write a frame.
	WriteWait = 10 * time.Second
	// PongWait is the time allowed between two pongs (or frames) from the
	// client before the socket is considered dead.
	PongWait = 60 * time.Second
	// PingPeriod is how often the server pings; less than PongWait.
	PingPeriod = 25 * time.Second
	// SessionCheckPeriod is how often the socket's session is checked, so
	// a logged out or expired session closes its sockets.
	SessionCheckPeriod = time.Minute
	// MaxFrameSize is the largest frame a client may send.
	MaxFrameSize = 4096
	// SendBuffer is the number of frames queued for a client before it is
	// closed as too slow.
	SendBuffer = 256
	// closeWait is how long a server that stops waits for the close frames
	// of its sockets to be sent.
	closeWait = time.Second
)

// Close codes sent to clients, beyond the standard ones.
const (
	closeGoingAway     = websocket.CloseGoingAway
	closePolicy        = websocket.ClosePolicyViolation
	closeSessionEnded  = 4401
	closeAccessRemoved = 4403
)

// Close reasons sent with closeGoingAway, which the metrics tell apart.
const (
	// reasonServerStopping closes the sockets of an instance that stops.
	reasonServerStopping = "server is stopping"
	// reasonWriteFailed closes a socket a frame or a ping could not be
	// written to (a dead connection, a write timeout).
	reasonWriteFailed = "write failed"
	// reasonExpired closes, with closeSessionEnded, the socket of a session
	// that reached its expiration. An ended session closes with its end
	// reason (signed_out, ended_elsewhere, password_changed,
	// password_reset, ended_by_admin, account_deactivated).
	reasonExpired = "expired"
)

// client is one socket of a user.
type client struct {
	conn       *websocket.Conn
	user       types.IDV7
	session    types.IDV7
	workspaces []types.IDV7
	// subscribed lists the workspaces whose subscription this socket holds,
	// under the instance's subsMtx.
	subscribed []types.IDV7
	// watched are the chats the socket watches, oldest first, under the
	// instance's clientsMtx.
	watched []watchKey
	// integration is set on an integration's socket: it gets the
	// integration's events only, never a member's frames.
	integration *integrationConn
	// idle is set while the socket's user is idle there (FrameIdle).
	idle atomic.Bool

	// While holding, during the catch-up, the live frames wait in held.
	holdMtx sync.Mutex
	holding bool
	held    [][]byte

	send chan []byte
	done chan struct{}
	// written is closed once the write loop ended, the close frame sent.
	written   chan struct{}
	closeOnce sync.Once
	// closeFrame is the close message the write loop sends before closing.
	closeFrame []byte
}

func newClient(conn *websocket.Conn, user, session types.IDV7, workspaces []types.IDV7) *client {
	return &client{
		conn:       conn,
		user:       user,
		session:    session,
		workspaces: workspaces,
		send:       make(chan []byte, SendBuffer),
		done:       make(chan struct{}),
		written:    make(chan struct{}),
	}
}

func (c *client) inWorkspace(ws types.IDV7) bool {
	return slices.Contains(c.workspaces, ws)
}

// enqueue queues a frame, after the catch-up when there is one; false
// when the client's buffer is full.
func (c *client) enqueue(payload []byte) bool {
	select {
	case <-c.done:
		return true
	default:
	}
	c.holdMtx.Lock()
	defer c.holdMtx.Unlock()
	if c.holding {
		if len(c.held) >= MaxHeldFrames {
			return false
		}
		c.held = append(c.held, payload)
		return true
	}
	select {
	case c.send <- payload:
		return true
	default:
		return false
	}
}

// enqueueWait queues a frame, waiting for room: false when the client
// closed first. Integration sockets never drop a frame: one too slow to
// take them is closed by its write deadline.
func (c *client) enqueueWait(payload []byte) bool {
	select {
	case <-c.done:
		return false
	case c.send <- payload:
		return true
	}
}

// release queues the frames held during the catch-up, in order, then lets
// the next ones through.
func (c *client) release() {
	for {
		c.holdMtx.Lock()
		held := c.held
		c.held = nil
		if len(held) == 0 {
			c.holding = false
			c.holdMtx.Unlock()
			return
		}
		c.holdMtx.Unlock()
		for _, payload := range held {
			if !c.enqueueWait(payload) {
				return
			}
		}
	}
}

// close asks the write loop to send a close frame and close the socket.
func (c *client) close(code int, reason string) {
	c.closeOnce.Do(func() {
		SocketsClosedTotal.Inc(closeReason(code, reason))
		c.closeFrame = websocket.FormatCloseMessage(code, reason)
		close(c.done)
	})
}

// writeLoop writes queued frames, pings the client and checks its
// session, until the client is closed.
func (i *Instance) writeLoop(c *client) {
	ping := time.NewTicker(PingPeriod)
	sessionCheck := time.NewTicker(SessionCheckPeriod)
	defer func() {
		ping.Stop()
		sessionCheck.Stop()
		_ = c.conn.Close()
		close(c.written)
	}()

	for {
		select {
		case payload := <-c.send:
			if payload == nil {
				// An integration's pump queued its socket's close after
				// its last events.
				c.close(c.integration.finalCode, c.integration.finalReason)
				continue
			}
			if !i.write(c, websocket.TextMessage, payload) {
				c.close(closeGoingAway, reasonWriteFailed)
				return
			}
		case <-ping.C:
			if !i.write(c, websocket.PingMessage, nil) {
				c.close(closeGoingAway, reasonWriteFailed)
				return
			}
		case <-sessionCheck.C:
			if c.integration != nil {
				signal(c.integration.check)
				continue
			}
			if active, reason := i.sessionActive(c.session); !active {
				c.close(closeSessionEnded, reason)
			}
		case <-c.done:
			_ = c.conn.SetWriteDeadline(time.Now().Add(WriteWait))
			_ = c.conn.WriteMessage(websocket.CloseMessage, c.closeFrame)
			return
		case <-i.runningCtx.Done():
			c.close(closeGoingAway, reasonServerStopping)
		}
	}
}

func (i *Instance) write(c *client, messageType int, payload []byte) bool {
	_ = c.conn.SetWriteDeadline(time.Now().Add(WriteWait))
	return c.conn.WriteMessage(messageType, payload) == nil
}

// readLoop reads client frames until the socket fails, then unregisters
// the client.
func (i *Instance) readLoop(c *client) {
	defer func() {
		c.close(closeGoingAway, "")
		i.unregister(c)
		SocketsOpen.Dec()
		if c.integration != nil {
			IntegrationsSocketsOpen.Dec()
		}
	}()

	c.conn.SetReadLimit(MaxFrameSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(PongWait))
	c.conn.SetPongHandler(func(string) error {
		if c.integration != nil {
			i.refreshIntegrationSlot(i.runningCtx, c)
		} else {
			i.touchPresence(i.runningCtx, c.user, !c.idle.Load())
		}
		return c.conn.SetReadDeadline(time.Now().Add(PongWait))
	})

	for {
		_, payload, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(PongWait))
		i.handleClientFrame(c, payload)
	}
}

// handleClientFrame answers the frames a client may send. An
// integration's socket may only ping.
func (i *Instance) handleClientFrame(c *client, payload []byte) {
	var f Frame
	if err := json.Unmarshal(payload, &f); err != nil {
		i.replyError(c, "invalid_frame")
		return
	}
	if c.integration != nil && f.Type != FramePing {
		i.replyError(c, "unknown_type")
		return
	}
	switch f.Type {
	case FramePing:
		i.reply(c, Frame{Type: FramePong})
	case FrameHeartbeat:
		i.touchPresence(i.runningCtx, c.user, !c.idle.Load())
	case FrameIdle:
		c.idle.Store(true)
	case FrameActive:
		c.idle.Store(false)
		i.touchPresence(i.runningCtx, c.user, true)
	case FrameChatWatch, FrameChatUnwatch:
		i.handleWatchFrame(c, f)
	default:
		h := i.clientFrameHandler(f.Type)
		if h == nil {
			i.replyError(c, "unknown_type")
			return
		}
		if f.Workspace == nil || !c.inWorkspace(*f.Workspace) {
			i.replyError(c, "invalid_workspace")
			return
		}
		h(i.runningCtx, c.user, *f.Workspace, f)
	}
}

func (i *Instance) reply(c *client, f Frame) {
	payload, err := json.Marshal(f)
	if err != nil {
		return
	}
	if c.integration != nil {
		// An integration's socket may be busy catching up: wait for room.
		if c.enqueueWait(payload) {
			FramesSentTotal.Inc(f.Type)
		}
		return
	}
	if !c.enqueue(payload) {
		FramesDroppedTotal.Inc()
		c.close(closePolicy, "client too slow")
		return
	}
	FramesSentTotal.Inc(f.Type)
}

func (i *Instance) replyError(c *client, code string) {
	data, _ := json.Marshal(errorData{Code: code})
	i.reply(c, Frame{Type: FrameError, Data: data})
}

// sessionActive tells whether a session still exists and has not expired,
// and when it has, why: its end reason, or "expired". A database error
// keeps the socket open.
func (i *Instance) sessionActive(session types.IDV7) (bool, string) {
	s, err := i.db.Read().GetRepository().SelectSessionByID(i.runningCtx, session)
	if db.IsErrNotFound(err) {
		return false, reasonExpired
	}
	if err != nil {
		i.logger.Warn("failed to check a socket's session", zap.Error(err))
		return true, ""
	}
	if s.Expiration.After(time.Now()) {
		return true, ""
	}
	if s.EndReason.Valid && s.EndReason.String != "" {
		return false, s.EndReason.String
	}
	return false, reasonExpired
}

// closeReason is the label of why a socket was closed, from the close
// code and reason it is closed with.
func closeReason(code int, reason string) string {
	switch code {
	case closeSessionEnded:
		if reason == reasonIntegrationRevoked {
			return "integration_revoked"
		}
		return "session_ended"
	case closeAccessRemoved:
		if reason == reasonIntegrationsOff {
			return "integrations_off"
		}
		return "removed"
	case closeInternalError:
		return "error"
	case closePolicy:
		return "too_slow"
	case closeGoingAway:
		switch reason {
		case reasonServerStopping:
			return "server_stop"
		case reasonWriteFailed:
			return "write_failed"
		}
	}
	return "client"
}
