package callnodes

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/iplimiter"
	"busypeople.tech/server/internal/pkg/metrics/exportersettings"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

const (
	// AttemptsPerMinute caps the connections an IP address opens per minute.
	AttemptsPerMinute = 30
	// EventCallEnded is the event of the end of a chat's call, of the chats
	// package as [TURNSecretKey].
	EventCallEnded = "call.ended"

	// endedReason is why a call ended when nothing tells.
	endedReason = "ended"

	handlerNodesChanged = "callnodes_changed"
	handlerSettings     = "callnodes_settings"
	handlerChatEvent    = "callnodes_chat_event"
	handlerCallEnded    = "callnodes_call_ended"
	handlerGuestRemoved = "callnodes_guest_removed"
	handlerBotChanged   = "callnodes_bot_changed"
)

// ControlTimings are the delays of the API's end of the control protocol.
type ControlTimings struct {
	// Hello is how long a node has to say hello.
	Hello time.Duration
	// Recheck is how long after a node connected its rooms are compared
	// again with the calls: a device missing both times left.
	Recheck time.Duration
	// Refresh is how often a node's configuration is checked, whatever was
	// announced.
	Refresh time.Duration
}

// DefaultControlTimings are the delays of the protocol.
func DefaultControlTimings() ControlTimings {
	return ControlTimings{Hello: 10 * time.Second, Recheck: 30 * time.Second, Refresh: time.Minute}
}

// Control is the API's end of the control protocol: the nodes connected to
// this instance.
type Control struct {
	nodes    *Instance
	broker   Broker
	timings  ControlTimings
	attempts *iplimiter.Limiter
	logger   *zap.Logger

	mu          sync.Mutex
	stopped     bool
	connections map[*connection]struct{}
	running     sync.WaitGroup
}

// NewControl creates the API's end of the control protocol.
func NewControl(nodes *Instance, timings ControlTimings) *Control {
	return &Control{
		nodes:       nodes,
		broker:      nodes.broker,
		timings:     timings,
		attempts:    iplimiter.New(AttemptsPerMinute, time.Minute),
		logger:      nodes.logger,
		connections: map[*connection]struct{}{},
	}
}

// Start listens to the changes of the nodes, the keys, the settings and the
// calls.
func (c *Control) Start() error {
	for _, h := range c.handlers() {
		if err := c.broker.RegisterHandler(h.name, h.channel, h.message, h.run); err != nil {
			return err
		}
	}
	return nil
}

// Stop closes every connection, for the nodes to go to another instance, and
// waits for their end.
func (c *Control) Stop(ctx context.Context) {
	for _, h := range c.handlers() {
		c.broker.UnregisterHandler(h.name, h.channel, h.message)
	}
	c.mu.Lock()
	c.stopped = true
	for conn := range c.connections {
		conn.stop()
	}
	c.mu.Unlock()
	done := make(chan struct{})
	go func() {
		c.running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// ServeHTTP opens the connection of a node: a WebSocket, with the node's key
// as bearer token.
func (c *Control) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	protocols := websocket.Subprotocols(r)
	if !websocket.IsWebSocketUpgrade(r) || !slices.ContainsFunc(protocols, func(p string) bool {
		return strings.HasPrefix(p, callcontrol.SubprotocolPrefix)
	}) {
		http.Error(w, "a WebSocket with the "+callcontrol.Subprotocol+" subprotocol is required", http.StatusBadRequest)
		return
	}
	addr := remoteaddr.Get(r.Context())
	if !c.attempts.Allow(addr.String(), time.Now()) {
		http.Error(w, "too many connections", http.StatusTooManyRequests)
		return
	}
	key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	row, err := c.nodes.byKey(r.Context(), key)
	if err != nil {
		http.Error(w, "try again later", http.StatusServiceUnavailable)
		return
	}
	if row == nil {
		c.logger.Warn("a call node with an unknown key was refused", zap.Stringer("address", &addr))
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unknown node key", http.StatusUnauthorized)
		return
	}
	upgrader := websocket.Upgrader{Subprotocols: []string{callcontrol.Subprotocol}}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn := callcontrol.NewSocket(ws, callcontrol.PingInterval, callcontrol.Silence)
	if !slices.Contains(protocols, callcontrol.Subprotocol) {
		c.logger.Error("a call node speaks another version of the control protocol",
			zap.Stringer("node", row.ID), zap.Strings("versions", protocols))
		conn.Close(callcontrol.CloseVersion, "the API speaks "+callcontrol.Subprotocol)
		return
	}
	c.Serve(conn, row.ID, hashNodeKey(key))
}

// Serve runs the connection of a node until it ends. The embedded SFU has no
// key: nil.
func (c *Control) Serve(conn callcontrol.Conn, node types.IDV7, keyHash []byte) {
	n := newConnection(c, conn, node, keyHash)
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		conn.Close(callcontrol.CloseStopping, "the API instance stops")
		return
	}
	c.connections[n] = struct{}{}
	c.running.Add(1)
	c.mu.Unlock()
	defer c.running.Done()
	defer func() {
		c.mu.Lock()
		delete(c.connections, n)
		c.mu.Unlock()
	}()
	n.run()
}

// newControlWithHooks runs the control protocol while the application does.
func newControlWithHooks(lc fx.Lifecycle, nodes *Instance) *Control {
	c := NewControl(nodes, DefaultControlTimings())
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error { return c.Start() },
		OnStop: func(ctx context.Context) error {
			c.Stop(ctx)
			return nil
		},
	})
	return c
}

// byKey finds the node of a key; nil when there is none.
func (i *Instance) byKey(ctx context.Context, key string) (*repository.CallsNode, error) {
	if !nodeKeyFormat.MatchString(key) {
		return nil, nil //nolint:nilnil // no node has such a key
	}
	row, err := i.db.Write().GetRepository().SelectCallNodeByKey(ctx, hashNodeKey(key))
	if db.IsErrNotFound(err) {
		return nil, nil //nolint:nilnil // no node has this key
	}
	if err != nil {
		i.logger.Warn("failed to find the node of a key", zap.Error(err))
		return nil, db.Error(err)
	}
	return row, nil
}

// handler is what the control protocol does of a message of the broker.
type handler struct {
	name    string
	channel broker.Channel
	message messages.Type
	run     broker.MessageHandler
}

func (c *Control) handlers() []handler {
	return []handler{
		{handlerNodesChanged, broker.ChannelSettings, messages.TypeCallNodesChanged, c.handleNodesChanged},
		{handlerSettings, broker.ChannelSettings, messages.TypeSettingUpdated, c.handleSettingUpdated},
		{handlerChatEvent, broker.ChannelChat, messages.TypeChatEvent, c.handleChatEvent},
		{handlerCallEnded, broker.ChannelChat, messages.TypeCallEnded, c.handleCallEnded},
		{handlerGuestRemoved, broker.ChannelChat, messages.TypeCallGuestRemoved, c.handleGuestRemoved},
		{handlerBotChanged, broker.ChannelChat, messages.TypeCallBotChanged, c.handleBotChanged},
	}
}

func (c *Control) handleNodesChanged(context.Context, pgx.Tx, *messages.Envelope) error {
	c.each((*connection).refresh)
	return nil
}

// handleSettingUpdated sends their configuration to the nodes when a setting
// it is made of changed.
func (c *Control) handleSettingUpdated(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.SettingUpdated](env)
	if err != nil {
		return err
	}
	if settings.InCategory(msg.Key, TURNSecretCategory) ||
		settings.InCategory(msg.Key, exportersettings.SettingsCategory) {
		c.each((*connection).refresh)
	}
	return nil
}

// handleChatEvent tells the node of a chat's call that it ended.
func (c *Control) handleChatEvent(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ChatEvent](env)
	if err != nil {
		return err
	}
	if msg.EventType != EventCallEnded {
		return nil
	}
	var call struct {
		ID        types.IDV7 `json:"id"`
		EndReason string     `json:"end_reason"`
	}
	if err = json.Unmarshal(msg.Data, &call); err != nil {
		c.logger.Warn("malformed call.ended event", zap.Error(err))
		return nil
	}
	c.endCall(call.ID, call.EndReason)
	return nil
}

// handleCallEnded tells the node of an event's call that it ended.
func (c *Control) handleCallEnded(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallEnded](env)
	if err != nil {
		return err
	}
	c.endCall(msg.CallID, msg.Reason)
	return nil
}

func (c *Control) endCall(call types.IDV7, reason string) {
	c.tell(call, callcontrol.TypeCallEnded, callcontrol.CallEnded{Call: call, Reason: cmp.Or(reason, endedReason)})
}

// handleGuestRemoved tells the node of a call that a guest lost access to it,
// or that a device of theirs left it.
func (c *Control) handleGuestRemoved(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallGuestRemoved](env)
	if err != nil {
		return err
	}
	if msg.Device == "" {
		c.tell(msg.CallID, callcontrol.TypeGuestRemoved, callcontrol.GuestRemoved{
			Call: msg.CallID, Guest: msg.GuestID, IssuedBefore: time.Now().UnixMilli(),
		})
		return nil
	}
	c.tell(msg.CallID, callcontrol.TypeDeviceRemoved, callcontrol.DeviceRemoved{
		Call: msg.CallID, Guest: msg.GuestID, Device: msg.Device, IssuedBefore: msg.LeftAt,
	})
	return nil
}

// handleBotChanged tells the node of a call what changed of a bot there.
func (c *Control) handleBotChanged(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallBotChanged](env)
	if err != nil {
		return err
	}
	c.tell(msg.Change.Call, callcontrol.TypeBotChanged, msg.Change)
	return nil
}

// tell queues a message for the nodes connected here that have a call's room.
func (c *Control) tell(call types.IDV7, t callcontrol.Type, data any) {
	m, err := callcontrol.NewMessage(t, data)
	if err != nil {
		c.logger.Error("failed to tell a node about a call", zap.Error(err), zap.Stringer("call", call))
		return
	}
	c.each(func(n *connection) { n.tell(call, m) })
}

func (c *Control) each(do func(*connection)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for n := range c.connections {
		do(n)
	}
}
