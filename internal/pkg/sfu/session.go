package sfu

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/chats"
)

// session is a signaling socket. Its reader runs the protocol; its writer
// sends the queued frames, then the close frame.
type session struct {
	i       *Instance
	id      string
	conn    *websocket.Conn
	started time.Time
	out     chan outItem
	done    chan struct{}
	once    sync.Once
	code    atomic.Int32

	claims chats.RoomClaims
	room   *room
	ice    []webrtc.ICEServer
	expiry *time.Timer

	windowStart time.Time
	windowCount int
}

// outItem is a frame to send, or the close that ends the socket.
type outItem struct {
	data   []byte
	close  bool
	reason string
}

// outQueue is how many frames may wait for a slow socket before it is
// dropped.
const outQueue = 256

// removedReason is the close reason of 4403.
const removedReason = "no longer allowed in this call"

func newSession(i *Instance, conn *websocket.Conn) *session {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	return &session{
		i:       i,
		id:      hex.EncodeToString(id),
		conn:    conn,
		started: time.Now(),
		out:     make(chan outItem, outQueue),
		done:    make(chan struct{}),
	}
}

func (s *session) run() {
	go s.write()
	if !s.join() {
		<-s.done
		return
	}
	leaving := s.read()
	s.expiry.Stop()
	s.room.do(func() { s.room.detach(s, leaving) })
	<-s.done
	s.i.logger.Debug("call session ended",
		zap.Stringer("call", s.claims.Call), zap.Stringer("user", s.claims.User),
		zap.String("device", s.claims.Device), zap.String("session", s.id),
		zap.Duration("duration", time.Since(s.started)), zap.Int32("close_code", s.code.Load()))
}

// join waits for the join frame and enters the room it names.
func (s *session) join() bool {
	_ = s.conn.SetReadDeadline(time.Now().Add(s.i.cfg.Timings.Join))
	f, ok := s.next()
	if !ok {
		return false
	}
	if f.Type != FrameJoin {
		s.fail(f, ErrorNotJoined, "join first")
		s.close(CloseBadRequest, "join first")
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	secret, err := s.i.roomSecret(ctx)
	if err != nil || secret == "" {
		s.i.logger.Error("no room token secret", zap.Error(err))
		s.close(CloseFailure, "SFU failure")
		return false
	}
	claims, err := chats.VerifyRoomToken(secret, f.Token, time.Now())
	if err != nil {
		s.close(CloseUnauthorized, "invalid room token")
		return false
	}
	s.claims = claims
	s.ice = s.i.iceServers(ctx)
	for range 3 {
		r, roomErr := s.i.room(claims)
		if roomErr != nil {
			s.close(CloseCallEnded, EndEnded)
			return false
		}
		result := joinClosed
		refused, reason := 0, ""
		r.call(func() {
			// Checked in turn with the removals, for none to slip in between.
			if refused, reason = s.i.refused(claims); refused == 0 {
				result = r.join(s, f.ID)
			}
		})
		if refused != 0 {
			r.do(r.finishIfEmpty)
			s.close(refused, reason)
			return false
		}
		if result == joinFull {
			s.close(CloseCallFull, "the call is full")
			return false
		}
		if result == joinOK {
			s.room = r
			s.expiry = time.AfterFunc(time.Until(time.Unix(claims.ExpiresAt, 0)), func() {
				s.close(CloseUnauthorized, "room token expired")
			})
			return true
		}
	}
	s.close(CloseFailure, "SFU failure")
	return false
}

// read runs the frames of a joined session, until it ends. Returns whether
// the device left.
func (s *session) read() bool {
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(s.i.cfg.Timings.Silence))
		f, ok := s.next()
		if !ok {
			return false
		}
		if !s.allowFrame() {
			continue
		}
		switch f.Type {
		case FramePing:
			s.send(OutFrame{Type: FramePong, Re: f.ID})
		case FrameLeave:
			s.close(CloseNormal, "left")
			return true
		case FrameRefresh:
			if !s.refresh(f) {
				return false
			}
		case FrameJoin:
			s.close(CloseBadRequest, "already joined")
			return false
		case FramePublishOffer, FrameSubscribeAnswer, FrameCandidate, FrameMute, FrameLayer:
			s.room.call(func() { s.room.handle(s, f) })
		}
	}
}

// next reads a frame. A socket that fails, goes silent or sends something
// else than JSON is closed.
func (s *session) next() (InFrame, bool) {
	_, data, err := s.conn.ReadMessage()
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			s.close(CloseTimeout, "timeout")
		} else {
			s.close(0, "")
		}
		return InFrame{}, false
	}
	var f InFrame
	if err = json.Unmarshal(data, &f); err != nil || f.Type == "" {
		s.close(CloseBadRequest, "frames are JSON objects with a type")
		return InFrame{}, false
	}
	return f, true
}

// refresh replaces the session's expiry with a new token's, for the same
// room and device.
func (s *session) refresh(f InFrame) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	secret, err := s.i.roomSecret(ctx)
	if err != nil {
		s.close(CloseFailure, "SFU failure")
		return false
	}
	c, err := chats.VerifyRoomToken(secret, f.Token, time.Now())
	if err != nil || c.Workspace != s.claims.Workspace || c.Chat != s.claims.Chat || c.Call != s.claims.Call ||
		c.User != s.claims.User || c.Device != s.claims.Device {
		s.close(CloseUnauthorized, "invalid room token")
		return false
	}
	if code, reason := s.i.refused(c); code != 0 {
		s.close(code, reason)
		return false
	}
	s.claims.ExpiresAt, s.claims.EndsAt = c.ExpiresAt, c.EndsAt
	s.expiry.Reset(time.Until(time.Unix(c.ExpiresAt, 0)))
	if r := s.room; r != nil {
		r.do(func() {
			r.scheduleEnd(c.EndsAt)
			r.renewed(s, c.IssuedAt)
		})
	}
	return true
}

// allowFrame drops the frames beyond [FramesPerSecond].
func (s *session) allowFrame() bool {
	now := time.Now()
	if now.Sub(s.windowStart) >= time.Second {
		s.windowStart, s.windowCount = now, 0
	}
	s.windowCount++
	return s.windowCount <= FramesPerSecond
}

// send queues a frame. A socket too slow to take it is closed.
func (s *session) send(f OutFrame) {
	data, err := json.Marshal(f)
	if err != nil {
		s.i.logger.Error("failed to encode a frame", zap.Error(err))
		return
	}
	select {
	case <-s.done:
	case s.out <- outItem{data: data}:
	default:
		s.close(CloseFailure, "socket too slow")
	}
}

// fail answers a request with an error frame.
func (s *session) fail(f InFrame, code, message string) {
	s.send(OutFrame{Type: FrameError, Re: f.ID, Code: code, Message: message})
}

// close ends the socket with a close code (0: no close frame, the socket
// dropped), after the frames already queued.
func (s *session) close(code int, reason string) {
	s.once.Do(func() {
		s.code.Store(int32(code))
		select {
		case s.out <- outItem{close: true, reason: reason}:
		default:
			_ = s.conn.Close()
		}
		// A writer stuck on a dead socket gives up.
		time.AfterFunc(2*time.Second, func() { _ = s.conn.Close() })
	})
}

func (s *session) write() {
	defer close(s.done)
	defer func() { _ = s.conn.Close() }()
	for item := range s.out {
		_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if item.close {
			if code := int(s.code.Load()); code != 0 {
				_ = s.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(code, item.reason))
			}
			return
		}
		if err := s.conn.WriteMessage(websocket.TextMessage, item.data); err != nil {
			s.close(0, "")
			return
		}
	}
}
