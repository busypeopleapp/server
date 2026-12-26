package callcontrol

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/types"
)

const (
	// MaxWaiting caps the events kept for the API: the oldest is dropped
	// first.
	MaxWaiting = 4096
	// maxClockGap is how far a node's clock may be from the API's before it
	// is told in the logs: room tokens expire by it.
	maxClockGap = 5 * time.Second
)

// errNoWelcome is returned when the API does not answer hello.
var errNoWelcome = errors.New("the API did not answer in time")

// Handler is what a node does of the API's messages. Its methods are called
// one at a time, and each may be called twice with the same message.
type Handler interface {
	// Configure replaces the configuration. It comes before the calls ended
	// and the guests removed meanwhile.
	Configure(c Config)
	EndCall(e CallEnded)
	RemoveGuest(r GuestRemoved)
	RemoveDevice(r DeviceRemoved)
	// ChangeBot applies what changed of a bot in a call.
	ChangeBot(b BotChanged)
	// Rooms gives the rooms open now, none for a TURN server.
	Rooms() []Room
	Load() Load
}

// Identity is what a node tells about itself.
type Identity struct {
	Version   string
	PublicIPs []string
	Features  []string
}

// Timings are the delays of a node's end.
type Timings struct {
	// RetryMin and RetryMax bound the delay between two attempts, which
	// doubles.
	RetryMin, RetryMax time.Duration
	// Restart is the longest delay after an API instance stopped.
	Restart time.Duration
	// Refused is the delay after a refusal that an admin must fix.
	Refused time.Duration
	// Welcome is how long the API has to answer hello.
	Welcome time.Duration
	// Load is how often the load is sent.
	Load time.Duration
}

// DefaultTimings are the delays of the protocol.
func DefaultTimings() Timings {
	return Timings{
		RetryMin: 500 * time.Millisecond,
		RetryMax: 30 * time.Second,
		Restart:  time.Second,
		Refused:  time.Minute,
		Welcome:  30 * time.Second,
		Load:     10 * time.Second,
	}
}

// event is a message kept until the API acknowledges it.
type event struct {
	message Message
	// left is the device it tells about, for a device_left.
	left *DeviceLeft
	// sent tells it was sent on the current connection, before on another.
	sent, before bool
}

// Client is a node's end of the protocol: it stays connected to the API, and
// keeps the events until they are acknowledged.
type Client struct {
	dial     Dialer
	handler  Handler
	identity Identity
	timings  Timings
	logger   *zap.Logger
	bootID   types.IDV7
	started  time.Time

	// up tells the API answered hello on the current connection.
	up atomic.Bool

	mu     sync.Mutex
	events []*event
	wake   chan struct{}
}

// NewClient creates a node's end; [Client.Run] connects it.
func NewClient(dial Dialer, handler Handler, identity Identity, timings Timings, logger *zap.Logger) *Client {
	return &Client{
		dial:     dial,
		handler:  handler,
		identity: identity,
		timings:  timings,
		logger:   log.ComponentLogger(logger, "callcontrol"),
		bootID:   types.NewIDV7Random(),
		started:  time.Now(),
		wake:     make(chan struct{}, 1),
	}
}

// RoomOpened tells the API that a room opened.
func (c *Client) RoomOpened(r RoomRef) { c.keep(TypeRoomOpened, r, nil) }

// RoomClosed tells the API that a room closed.
func (c *Client) RoomClosed(r RoomRef) { c.keep(TypeRoomClosed, r, nil) }

// DeviceLeft tells the API that a device left for good.
func (c *Client) DeviceLeft(d DeviceLeft) { c.keep(TypeDeviceLeft, d, &d) }

// QuotaReached tells the API that a call ran out of call hours.
func (c *Client) QuotaReached(q QuotaReached) { c.keep(TypeQuotaReached, q, nil) }

// BotState tells the API that a bot reached its room, or lost it.
func (c *Client) BotState(b BotState) { c.keep(TypeBotState, b, nil) }

// AudioRefused tells the API that a person refused a bot their audio.
func (c *Client) AudioRefused(r AudioRefused) { c.keep(TypeAudioRefused, r, nil) }

// Connected tells whether the API can be told now.
func (c *Client) Connected() bool { return c.up.Load() }

// DeviceBack forgets that a device left, when it comes back before the API
// heard of it: a long cut must not remove someone who is in the call.
func (c *Client) DeviceBack(call, user types.IDV7, device string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = slices.DeleteFunc(c.events, func(e *event) bool {
		return e.left != nil && e.left.Call == call && e.left.User == user && e.left.Device == device
	})
	ChannelEventsWaiting.Set(float64(len(c.events)))
}

// Run keeps the node connected until ctx ends.
func (c *Client) Run(ctx context.Context) {
	retry := c.timings.RetryMin
	for {
		start := time.Now()
		err := c.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) >= c.timings.RetryMax {
			retry = c.timings.RetryMin
		}
		var wait time.Duration
		wait, retry = c.nextAttempt(err, retry)
		c.log(err, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// keep queues an event until it is acknowledged.
func (c *Client) keep(t Type, data any, left *DeviceLeft) {
	m, err := NewMessage(t, data)
	if err != nil {
		c.logger.Error("failed to tell the API an event", zap.Error(err))
		return
	}
	c.mu.Lock()
	if len(c.events) >= MaxWaiting {
		c.events = slices.Delete(c.events, 0, 1)
		ChannelDroppedTotal.Inc()
	}
	c.events = append(c.events, &event{message: m, left: left})
	ChannelEventsWaiting.Set(float64(len(c.events)))
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// refused tells whether the API refused the node for a reason that only an
// admin can fix.
func refused(err error) bool {
	if errors.Is(err, ErrKeyRefused) {
		return true
	}
	closed, ok := errors.AsType[CloseError](err)
	return ok && (closed.Code == CloseRevoked || closed.Code == CloseReplaced || closed.Code == CloseVersion)
}

// nextAttempt is how long to wait after a connection ended, and the delay of
// the attempt that follows. Delays are random in part: every node loses its
// connection at once when an API instance stops.
func (c *Client) nextAttempt(err error, retry time.Duration) (time.Duration, time.Duration) {
	if refused(err) {
		return c.timings.Refused, c.timings.RetryMin
	}
	if closed, ok := errors.AsType[CloseError](err); ok && closed.Code == CloseStopping {
		return jitter(0, c.timings.Restart), c.timings.RetryMin
	}
	return jitter(retry/2, retry), min(2*retry, c.timings.RetryMax)
}

// jitter is a random duration between two.
func jitter(from, to time.Duration) time.Duration {
	if to <= from {
		return to
	}
	return from + rand.N(to-from) //nolint:gosec // spreads the reconnections, nothing secret
}

func (c *Client) log(err error, wait time.Duration) {
	fields := []zap.Field{zap.Error(err), zap.Duration("retry_in", wait)}
	closed, ok := errors.AsType[CloseError](err)
	switch {
	case refused(err), ok && closed.Code == CloseInvalid, errors.Is(err, ErrInvalidMessage):
		c.logger.Error("the API refused this node", fields...)
	case ok && closed.Code == CloseStopping:
		c.logger.Info("the API instance stops, connecting to another", fields...)
	default:
		c.logger.Warn("not connected to the API", fields...)
	}
}

// connect opens a connection, and runs it until it ends.
func (c *Client) connect(ctx context.Context) error {
	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	defer close(done)
	defer ChannelConnected.Set(0)
	defer c.up.Store(false)
	c.mu.Lock()
	for _, e := range c.events {
		e.before, e.sent = e.before || e.sent, false
	}
	c.mu.Unlock()
	hello, err := NewMessage(TypeHello, Hello{
		Version: c.identity.Version, BootID: c.bootID, StartedAt: c.started, Clock: time.Now(),
		PublicIPs: c.identity.PublicIPs, Rooms: c.handler.Rooms(), Features: c.identity.Features,
	})
	if err != nil {
		conn.Close(CloseNormal, "")
		return err
	}
	in := Receive(conn, done)
	if err = conn.Write(hello); err == nil {
		err = c.exchange(ctx, conn, in)
	}
	switch {
	case ctx.Err() != nil:
		conn.Close(CloseNormal, "the node stops")
	case errors.Is(err, ErrInvalidMessage):
		conn.Close(CloseInvalid, "invalid message")
	default:
		conn.Close(CloseNormal, "")
	}
	return err
}

// exchange runs a connection after hello.
func (c *Client) exchange(ctx context.Context, conn Conn, in <-chan Received) error {
	late := time.NewTimer(c.timings.Welcome)
	defer late.Stop()
	load := time.NewTicker(c.timings.Load)
	defer load.Stop()
	welcomed := false
	// Events and loads wait for the welcome.
	var wake <-chan struct{}
	var tick <-chan time.Time
	for {
		var err error
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-late.C:
			return errNoWelcome
		case r := <-in:
			if r.Err != nil {
				return r.Err
			}
			err = c.handle(conn, r.Message)
			if err == nil && r.Message.Type == TypeWelcome && !welcomed {
				welcomed, wake, tick = true, c.wake, load.C
				late.Stop()
				err = c.connected(conn)
			}
		case <-wake:
			err = c.flush(conn)
		case <-tick:
			err = c.sendLoad(conn)
		}
		if err != nil {
			return err
		}
	}
}

// connected starts the exchange once the API answered hello.
func (c *Client) connected(conn Conn) error {
	ChannelConnected.Set(1)
	c.up.Store(true)
	c.logger.Info("connected to the API")
	if err := c.sendLoad(conn); err != nil {
		return err
	}
	return c.flush(conn)
}

func (c *Client) sendLoad(conn Conn) error {
	m, err := NewMessage(TypeLoad, c.handler.Load())
	if err != nil {
		return err
	}
	return conn.Write(m)
}

// flush sends the events not sent yet on this connection, in their order.
func (c *Client) flush(conn Conn) error {
	c.mu.Lock()
	var messages []Message
	for _, e := range c.events {
		if e.sent {
			continue
		}
		e.sent = true
		if e.before {
			ChannelResentTotal.Inc()
		}
		messages = append(messages, e.message)
	}
	c.mu.Unlock()
	for _, m := range messages {
		if err := conn.Write(m); err != nil {
			return err
		}
	}
	return nil
}

// acked forgets an event the API acknowledged.
func (c *Client) acked(id types.IDV7) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = slices.DeleteFunc(c.events, func(e *event) bool { return e.message.ID == id })
	ChannelEventsWaiting.Set(float64(len(c.events)))
}

// handle runs a message of the API, then acknowledges it: the API knows from
// it which keys the node holds.
func (c *Client) handle(conn Conn, m Message) error {
	switch m.Type { //nolint:exhaustive // the others are a node's messages
	case TypeAck:
		c.acked(m.ID)
		return nil
	case TypeListRooms:
		answer, err := NewMessage(TypeRooms, Rooms{Rooms: c.handler.Rooms()})
		if err != nil {
			return err
		}
		if err = conn.Write(answer); err != nil {
			return err
		}
	case TypeWelcome:
		w, err := Decode[Welcome](m)
		if err != nil {
			return err
		}
		c.welcome(w)
	case TypeConfig:
		if err := apply(m, c.handler.Configure); err != nil {
			return err
		}
	case TypeCallEnded:
		if err := apply(m, c.handler.EndCall); err != nil {
			return err
		}
	case TypeGuestRemoved:
		if err := apply(m, c.handler.RemoveGuest); err != nil {
			return err
		}
	case TypeDeviceRemoved:
		if err := apply(m, c.handler.RemoveDevice); err != nil {
			return err
		}
	case TypeBotChanged:
		if err := apply(m, c.handler.ChangeBot); err != nil {
			return err
		}
	default:
		// A newer API may send more than this node knows.
		c.logger.Warn("unknown control message, ignored", zap.String("type", string(m.Type)))
	}
	return conn.Write(Ack(m.ID))
}

// apply decodes a message for its handler.
func apply[T any](m Message, run func(T)) error {
	data, err := Decode[T](m)
	if err != nil {
		return err
	}
	run(data)
	return nil
}

func (c *Client) welcome(w Welcome) {
	if gap := time.Since(w.Clock).Abs(); gap > maxClockGap {
		c.logger.Warn("this node's clock differs from the API's: set it with NTP, or calls may refuse people",
			zap.Duration("gap", gap))
	}
	c.handler.Configure(w.Config)
	for _, e := range w.EndedCalls {
		c.handler.EndCall(e)
	}
	for _, r := range w.RemovedDevices {
		c.handler.RemoveDevice(r)
	}
	for _, b := range w.Bots {
		c.handler.ChangeBot(b)
	}
}
