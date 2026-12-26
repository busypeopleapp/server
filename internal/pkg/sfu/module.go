// Package sfu is the selective forwarding unit of calls: one room per call,
// where each device publishes its tracks and receives the others'. It
// stores nothing, trusts only room tokens (package roomtoken), and gets its
// configuration from the API, with the control protocol (package
// callcontrol). The protocol browsers speak is in cmd/sfu/README.md.
package sfu

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/iplimiter"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/roomtoken"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/pkg/version"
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

// Module is the fx module of the SFU server (cmd/sfu).
var Module = fx.Module("sfu",
	fx.Provide(newStandaloneConfig),
	fx.Provide(fx.Annotate(newWithHooks, fx.From(new(*exporter.Instance)))),
	fx.Invoke(func(*Instance) {}),
)

// Instance is the SFU: its rooms, by call.
type Instance struct {
	cfg      Config
	metrics  Metrics
	logger   *zap.Logger
	api      *webrtc.API
	upgrades *iplimiter.Limiter
	// remoteAddr resolves the client address of sockets; embedded, the
	// API server resolved it already.
	remoteAddr *remoteaddr.Resolver
	control    *callcontrol.Client
	meter      *callcontrol.Meter
	// sent counts the media bytes forwarded.
	sent atomic.Uint64
	// setup is what the API configured; nil until it did.
	setup atomic.Pointer[setup]

	// running is the control channel's, ended by cancel.
	running sync.WaitGroup
	cancel  context.CancelFunc

	mu    sync.Mutex
	rooms map[types.IDV7]*room
	// ended remembers the calls that ended, to refuse tokens still valid.
	ended map[types.IDV7]time.Time
	// removed remembers when guests lost access to a call, to refuse the
	// tokens signed before.
	removed map[callGuest]removal
	// gone remembers the bots that left a call, to refuse their tokens.
	gone map[types.IDV7]time.Time
	// refusals are those given to this SFU that the API recorded nothing
	// newer than.
	refusals map[refusal]refused
}

// callGuest is a guest in a call, on a device, or on all without one.
type callGuest struct {
	call, guest types.IDV7
	device      string
}

// removal is when a guest lost access: the tokens signed until issuedBefore
// (Unix milliseconds, the API's clock) are refused.
type removal struct {
	issuedBefore int64
	// at is when the SFU heard of it, on its own clock.
	at time.Time
}

// New creates the SFU, which connects to the API with dial. The metrics
// server takes its configuration from the API; nil when it is not the SFU's
// own (embedded).
func New(dial callcontrol.Dialer, m Metrics, cfg Config, logger *zap.Logger) (*Instance, error) {
	api, err := newAPI(cfg)
	if err != nil {
		return nil, err
	}
	i := &Instance{
		cfg:        cfg,
		metrics:    m,
		logger:     log.ComponentLogger(logger, "sfu"),
		api:        api,
		upgrades:   iplimiter.New(UpgradesPerMinute, time.Minute),
		remoteAddr: remoteaddr.New(cfg.TrustedProxies, "SFU_TRUSTED_PROXIES", logger),
		cancel:     func() {},
		rooms:      map[types.IDV7]*room{},
		ended:      map[types.IDV7]time.Time{},
		removed:    map[callGuest]removal{},
		gone:       map[types.IDV7]time.Time{},
		refusals:   map[refusal]refused{},
	}
	i.meter = callcontrol.NewMeter(i.sent.Load)
	i.control = callcontrol.NewClient(dial, i,
		callcontrol.Identity{
			Version: version.Semver(), PublicIPs: cfg.PublicIPs, Features: []string{callcontrol.FeatureBots},
		}, cfg.Timings.Control, logger)
	return i, nil
}

// Start connects to the API, and stays connected until [Instance.Stop].
func (i *Instance) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	i.cancel = cancel
	i.running.Go(func() { i.control.Run(ctx) })
}

// Stop closes every room, and the control channel. It waits until the devices
// are told, which a dead socket delays by 2 s at most.
func (i *Instance) Stop() {
	i.cancel()
	i.running.Wait()
	var closing []*session
	for _, r := range i.openRooms() {
		r.call(func() {
			for _, p := range r.parts {
				if p.sess != nil {
					closing = append(closing, p.sess)
				}
			}
			r.end(websocket.CloseGoingAway, "SFU is stopping")
		})
	}
	for _, s := range closing {
		<-s.done
	}
}

// Handler serves the signaling sockets.
func (i *Instance) Handler() http.Handler {
	return i.remoteAddr.Middleware(http.HandlerFunc(i.serveHTTP))
}

// newWithHooks bridges its first params (fx.From), then serves the
// signaling sockets while the app runs.
func newWithHooks(m Metrics, lc fx.Lifecycle, cfg Config, logger *zap.Logger) (*Instance, error) {
	dial, err := callcontrol.Dial(cfg.ControlURL, cfg.ControlKey)
	if err != nil {
		return nil, err
	}
	i, err := New(dial, m, cfg, logger)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: i.Handler(), ReadHeaderTimeout: 10 * time.Second}
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			listener, listenErr := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
			if listenErr != nil {
				return fmt.Errorf("failed to listen on %s: %w", cfg.Listen, listenErr)
			}
			i.Start()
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

func (i *Instance) serveHTTP(w http.ResponseWriter, r *http.Request) {
	current := i.setup.Load()
	if current == nil {
		http.Error(w, "the SFU waits for its configuration from the API", http.StatusServiceUnavailable)
		return
	}
	// Embedded, the API server's router matched the path already.
	if !i.cfg.Embedded && r.URL.Path != current.path {
		http.NotFound(w, r)
		return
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

// refused tells whether a room token is no longer good: signed with a key
// dropped since, of a bot that left the call, or, for a guest, before they lost access to the call or
// their device left it. Gives the code to close its socket with, 0 when it
// is good. After a device left, the API gives another token.
func (i *Instance) refused(c roomtoken.Claims) (int, string) {
	if !i.setup.Load().holds(c.KeyID) {
		return CloseUnauthorized, invalidTokenReason
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if !c.Bot.Zero() {
		if _, ok := i.gone[c.Bot]; ok {
			return CloseRemoved, removedReason
		}
		return 0, ""
	}
	if !c.Guest {
		return 0, ""
	}
	if r, ok := i.removed[callGuest{c.Call, c.User, ""}]; ok && c.IssuedAt <= r.issuedBefore {
		return CloseRemoved, removedReason
	}
	if r, ok := i.removed[callGuest{c.Call, c.User, c.Device}]; ok && c.IssuedAt <= r.issuedBefore {
		return CloseUnauthorized, invalidTokenReason
	}
	return 0, ""
}

// room returns the room of a call, opening it.
func (i *Instance) room(c roomtoken.Claims) (*room, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, ok := i.ended[c.Call]; ok {
		return nil, ErrCallEnded
	}
	r := i.rooms[c.Call]
	if r == nil {
		r = newRoom(i, c)
		i.rooms[c.Call] = r
		// Told under the lock, for the API to hear of the rooms of a call in
		// their order.
		i.control.RoomOpened(callcontrol.RoomRef{Workspace: r.workspace, Call: r.callID})
	}
	return r, nil
}

// dropRoom forgets a closed room.
func (i *Instance) dropRoom(r *room) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.rooms[r.callID] == r {
		delete(i.rooms, r.callID)
		i.control.RoomClosed(callcontrol.RoomRef{Workspace: r.workspace, Call: r.callID})
	}
}

// openRooms are the rooms open now.
func (i *Instance) openRooms() []*room {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Collect(maps.Values(i.rooms))
}
