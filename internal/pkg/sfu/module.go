// Package sfu is the selective forwarding unit of calls: one room per call,
// where each device publishes its tracks and receives the others'. It
// stores nothing and trusts only room tokens (chats.VerifyRoomToken). The
// protocol browsers speak is in cmd/sfu/README.md.
package sfu

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/pion/webrtc/v4"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/iplimiter"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// Limits of the signaling sockets.
const (
	// UpgradesPerMinute caps the sockets an IP address opens per minute.
	UpgradesPerMinute = 30
	// FramesPerSecond caps the frames a session sends; extra ones are
	// dropped.
	FramesPerSecond = 50
	// MaxFrameSize caps a frame (SDP offers are the largest).
	MaxFrameSize = 64 * 1024
)

// ErrCallEnded is returned when joining a call this SFU saw end.
var ErrCallEnded = errors.New("call ended")

// Module is the fx module of the SFU.
var Module = fx.Module("sfu",
	fx.Provide(newConfig),
	fx.Provide(fx.Annotate(
		newWithHooks,
		fx.From(new(*settings.Instance), new(*broker.Instance)),
	)),
	fx.Invoke(func(*Instance) {}),
)

// EmbeddedModule runs the SFU inside the API server: its sockets are served
// by the sfu REST resource, and calls use it where the instance settings
// name no SFU (see [chats.Instance.UseEmbeddedSFU]).
var EmbeddedModule = fx.Module("sfu",
	fx.Provide(newConfig),
	fx.Provide(fx.Annotate(
		newEmbedded,
		fx.From(new(*settings.Instance), new(*broker.Instance)),
	)),
	fx.Invoke(useEmbedded),
)

// EmbeddedPath is where the API server serves the embedded SFU.
const EmbeddedPath = "/sfu"

// Instance is the SFU: its rooms, by call.
type Instance struct {
	cfg Config
	// embedded is set when the SFU runs in the API server: the router
	// already matched its path.
	embedded bool
	settings Settings
	broker   Broker
	logger   *zap.Logger
	api      *webrtc.API
	upgrades *iplimiter.Limiter
	// remoteAddr resolves the client address of sockets; embedded, the
	// API server resolved it already.
	remoteAddr *remoteaddr.Resolver

	mu    sync.Mutex
	rooms map[types.IDV7]*room
	// ended remembers the calls that ended, to refuse tokens still valid.
	ended map[types.IDV7]time.Time
	// removed remembers when guests lost access to a call, to refuse the
	// tokens signed before.
	removed map[callGuest]time.Time

	// watched counts the rooms of each workspace, whose chat events this
	// instance receives while it has some.
	watchMu sync.Mutex
	watched map[types.IDV7]int
}

// callGuest is a guest in a call, on a device, or on all without one.
type callGuest struct {
	call, guest types.IDV7
	device      string
}

// New creates the SFU. Bridged (fx.From) params come first.
func New(sts Settings, brk Broker, cfg Config, logger *zap.Logger) (*Instance, error) {
	api, err := newAPI(cfg)
	if err != nil {
		return nil, err
	}
	return &Instance{
		cfg:        cfg,
		settings:   sts,
		broker:     brk,
		logger:     log.ComponentLogger(logger, "sfu"),
		api:        api,
		upgrades:   iplimiter.New(UpgradesPerMinute, time.Minute),
		remoteAddr: remoteaddr.New(cfg.TrustedProxies, "SFU_TRUSTED_PROXIES", logger),
		rooms:      map[types.IDV7]*room{},
		ended:      map[types.IDV7]time.Time{},
		removed:    map[callGuest]time.Time{},
		watched:    map[types.IDV7]int{},
	}, nil
}

// Start subscribes to the end of calls, and to the removal of guests.
func (i *Instance) Start() error {
	if err := i.broker.RegisterHandler(
		handlerGuestRemoved, broker.ChannelChat, messages.TypeCallGuestRemoved, i.handleGuestRemoved); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(
		handlerCallEnded, broker.ChannelChat, messages.TypeCallEnded, i.handleCallEnded); err != nil {
		return err
	}
	return i.broker.RegisterHandler(handlerName, broker.ChannelChat, messages.TypeChatEvent, i.handleChatEvent)
}

// Stop closes every room.
func (i *Instance) Stop() {
	i.broker.UnregisterHandler(handlerName, broker.ChannelChat, messages.TypeChatEvent)
	i.broker.UnregisterHandler(handlerGuestRemoved, broker.ChannelChat, messages.TypeCallGuestRemoved)
	i.broker.UnregisterHandler(handlerCallEnded, broker.ChannelChat, messages.TypeCallEnded)
	i.mu.Lock()
	rooms := make([]*room, 0, len(i.rooms))
	for _, r := range i.rooms {
		rooms = append(rooms, r)
	}
	i.mu.Unlock()
	for _, r := range rooms {
		r.do(func() { r.end(websocket.CloseGoingAway, "SFU is stopping") })
	}
}

// EmbeddedURL is the address of the embedded SFU, from the API's public
// address: ws(s)://<api>/sfu.
func EmbeddedURL(publicURL string) string {
	u := strings.TrimSuffix(publicURL, "/")
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	return u + EmbeddedPath
}

// Handler serves the signaling sockets.
func (i *Instance) Handler() http.Handler {
	return i.remoteAddr.Middleware(http.HandlerFunc(i.serveHTTP))
}

// Rooms is the number of rooms open.
func (i *Instance) Rooms() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.rooms)
}

const (
	handlerName         = "sfu_call_ended"
	handlerGuestRemoved = "sfu_call_guest_removed"
	handlerCallEnded    = "sfu_call_ended"
)

// newWithHooks bridges its first params (fx.From), then serves the
// signaling sockets while the app runs.
func newWithHooks(sts Settings, brk Broker, lc fx.Lifecycle, cfg Config, logger *zap.Logger) (*Instance, error) {
	i, err := New(sts, brk, cfg, logger)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: i.Handler(), ReadHeaderTimeout: 10 * time.Second}
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if startErr := i.Start(); startErr != nil {
				return startErr
			}
			listener, listenErr := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
			if listenErr != nil {
				return fmt.Errorf("failed to listen on %s: %w", cfg.Listen, listenErr)
			}
			i.logger.Info("SFU listening", zap.String("address", cfg.Listen),
				zap.Uint16("udp_port_min", cfg.UDPPortMin), zap.Uint16("udp_port_max", cfg.UDPPortMax))
			go func() {
				if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
					i.logger.Error("SFU server failed", zap.Error(serveErr))
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.Stop()
			return server.Shutdown(ctx)
		},
	})
	return i, nil
}

// newEmbedded runs the SFU inside the API server: no listener of its own.
func newEmbedded(
	sts Settings, brk Broker, lc fx.Lifecycle, cfg Config, logger *zap.Logger,
) (*Instance, error) {
	i, err := New(sts, brk, cfg, logger)
	if err != nil {
		return nil, err
	}
	i.embedded = true
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			i.logger.Info("SFU embedded in the API server", zap.String("path", EmbeddedPath),
				zap.Uint16("udp_port_min", cfg.UDPPortMin), zap.Uint16("udp_port_max", cfg.UDPPortMax))
			return i.Start()
		},
		OnStop: func(context.Context) error {
			i.Stop()
			return nil
		},
	})
	return i, nil
}

// useEmbedded makes calls use the embedded SFU where the settings name none.
func useEmbedded(c *chats.Instance, restCfg rest.Config) {
	c.UseEmbeddedSFU(EmbeddedURL(restCfg.PublicURL))
}

func (i *Instance) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if !i.embedded {
		path, err := i.path(r.Context())
		if err != nil {
			i.logger.Error("failed to read the SFU address", zap.Error(err))
			http.Error(w, "SFU failure", http.StatusInternalServerError)
			return
		}
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
	}
	if !websocket.IsWebSocketUpgrade(r) || !slices.Contains(websocket.Subprotocols(r), Subprotocol) {
		http.Error(w, "a WebSocket with the "+Subprotocol+" subprotocol is required", http.StatusBadRequest)
		return
	}
	addr := remoteaddr.Get(r.Context())
	ip := addr.String()
	if !i.upgrades.Allow(ip, time.Now()) {
		http.Error(w, "too many connections", http.StatusTooManyRequests)
		return
	}
	upgrader := websocket.Upgrader{
		Subprotocols: []string{Subprotocol},
		// Room tokens travel in frames, not cookies: any origin may connect.
		CheckOrigin: func(*http.Request) bool { return true },
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(MaxFrameSize)
	newSession(i, conn).run()
}

// path is the path of calls.sfu_url, where sockets connect.
func (i *Instance) path(ctx context.Context) (string, error) {
	raw, err := i.settings.GetString(ctx, chats.SettingsCategory, chats.SettingsCallSFUURL)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" {
		return "/", nil //nolint:nilerr // a malformed address serves the root
	}
	return u.Path, nil
}

// handleChatEvent closes the room of a call that ended.
func (i *Instance) handleChatEvent(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ChatEvent](env)
	if err != nil {
		return err
	}
	if msg.EventType != chats.EventCallEnded {
		return nil
	}
	var call struct {
		ID        types.IDV7 `json:"id"`
		EndReason string     `json:"end_reason"`
	}
	if err = json.Unmarshal(msg.Data, &call); err != nil {
		i.logger.Warn("malformed call.ended event", zap.Error(err))
		return nil
	}
	i.endCall(call.ID, cmp.Or(call.EndReason, EndEnded))
	return nil
}

// handleCallEnded ends the room of an event's call.
func (i *Instance) handleCallEnded(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallEnded](env)
	if err != nil {
		return err
	}
	i.endCall(msg.CallID, cmp.Or(msg.Reason, EndEnded))
	return nil
}

// handleGuestRemoved closes the sessions of a guest who lost access to a
// call, or that of a device of theirs that left it, unless it is back
// since.
func (i *Instance) handleGuestRemoved(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.CallGuestRemoved](env)
	if err != nil {
		return err
	}
	now := time.Now()
	i.mu.Lock()
	for g, at := range i.removed {
		if now.Sub(at) > chats.GuestCallAccessTTL {
			delete(i.removed, g)
		}
	}
	at := now
	if msg.Device != "" {
		at = time.UnixMilli(msg.LeftAt)
	}
	i.removed[callGuest{msg.CallID, msg.GuestID, msg.Device}] = at
	r := i.rooms[msg.CallID]
	i.mu.Unlock()
	if r != nil {
		r.do(func() { r.removeGuest(msg.GuestID, msg.Device, at.UnixMilli()) })
	}
	return nil
}

// refused tells whether a room token of a guest was signed before they lost
// access to the call, or before its device left it: the code to close its
// socket with, 0 when it is good. After a device left, the API gives
// another token.
func (i *Instance) refused(c chats.RoomClaims) (int, string) {
	if !c.Guest {
		return 0, ""
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if at, ok := i.removed[callGuest{c.Call, c.User, ""}]; ok && c.IssuedAt <= at.UnixMilli() {
		return CloseRemoved, removedReason
	}
	if at, ok := i.removed[callGuest{c.Call, c.User, c.Device}]; ok && c.IssuedAt <= at.UnixMilli() {
		return CloseUnauthorized, "invalid room token"
	}
	return 0, ""
}

// endCall closes a call's room, telling why, and refuses its tokens from
// now on.
func (i *Instance) endCall(call types.IDV7, reason string) {
	now := time.Now()
	i.mu.Lock()
	for id, at := range i.ended {
		if now.Sub(at) > chats.CallAccessTTL {
			delete(i.ended, id)
		}
	}
	i.ended[call] = now
	r := i.rooms[call]
	i.mu.Unlock()
	if r != nil {
		r.do(func() { r.end(CloseCallEnded, reason) })
	}
}

// room returns the room of a call, opening it.
func (i *Instance) room(c chats.RoomClaims) (*room, error) {
	i.mu.Lock()
	if _, ok := i.ended[c.Call]; ok {
		i.mu.Unlock()
		return nil, ErrCallEnded
	}
	r := i.rooms[c.Call]
	opened := r == nil
	if opened {
		r = newRoom(i, c)
		i.rooms[c.Call] = r
	}
	i.mu.Unlock()
	if opened {
		i.watch(c.Workspace)
	}
	return r, nil
}

// dropRoom forgets a closed room.
func (i *Instance) dropRoom(r *room) {
	i.mu.Lock()
	if i.rooms[r.callID] == r {
		delete(i.rooms, r.callID)
	}
	i.mu.Unlock()
	i.unwatch(r.workspace)
}

func (i *Instance) watch(workspace types.IDV7) {
	i.watchMu.Lock()
	defer i.watchMu.Unlock()
	i.watched[workspace]++
	if i.watched[workspace] > 1 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := i.broker.Subscribe(ctx, broker.ChannelChat, workspace.String()); err != nil {
		i.logger.Error("failed to receive the chat events of a workspace", zap.Error(err),
			zap.Stringer("workspace", workspace))
	}
}

func (i *Instance) unwatch(workspace types.IDV7) {
	i.watchMu.Lock()
	defer i.watchMu.Unlock()
	i.watched[workspace]--
	if i.watched[workspace] > 0 {
		return
	}
	delete(i.watched, workspace)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := i.broker.Unsubscribe(ctx, broker.ChannelChat, workspace.String()); err != nil {
		i.logger.Warn("failed to stop receiving the chat events of a workspace", zap.Error(err),
			zap.Stringer("workspace", workspace))
	}
}

// deviceGone tells the API a device left a room for good, without
// leaving: its socket dropped and it did not come back in time.
func (i *Instance) deviceGone(r *room, p *participant) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewCallDeviceLeft(r.workspace, r.chat, r.callID, p.user, p.device, p.guest)); err != nil {
		i.logger.Error("failed to tell a lost call device", zap.Error(err),
			zap.Stringer("call", r.callID), zap.Stringer("user", p.user))
	}
}

// quotaReached tells the API a room ended as the workspace ran out of its
// monthly call hours, so it ends the call.
func (i *Instance) quotaReached(r *room) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal,
		messages.NewCallQuotaReached(r.workspace, r.chat, r.callID)); err != nil {
		i.logger.Error("failed to tell a call ran out of call hours", zap.Error(err), zap.Stringer("call", r.callID))
	}
}

// roomSecret reads the secret of room tokens.
func (i *Instance) roomSecret(ctx context.Context) (string, error) {
	return i.settings.GetString(ctx, chats.SettingsCategory, chats.SettingsCallSFUSecret)
}

// iceServers are the STUN servers of calls.ice_urls: the SFU needs no TURN
// relay, it has a public address.
func (i *Instance) iceServers(ctx context.Context) []webrtc.ICEServer {
	raw, err := i.settings.GetString(ctx, chats.SettingsCategory, chats.SettingsCallICEURLs)
	if err != nil {
		i.logger.Warn("failed to read the STUN servers", zap.Error(err))
		return nil
	}
	return stunServers(raw)
}
