// Package turn is the STUN/TURN server of calls, on pion/turn: it lets
// call devices find their public address, and relays their media when
// they cannot reach the SFU directly. It accepts the short-lived TURN REST
// credentials the API hands out (package roomtoken), with the keys it gets
// from the API (package callcontrol). See README.md.
package turn

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/pion/turn/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/pkg/version"
)

// Reasons a request is refused, in the refused_total metric.
const (
	RefusedAuth  = "auth"
	RefusedQuota = "quota"
	RefusedPeer  = "peer"
)

// Module is the fx module of the STUN/TURN server.
var Module = fx.Module("turn",
	fx.Provide(newConfig),
	fx.Provide(fx.Annotate(newWithHooks, fx.From(new(*exporter.Instance)))),
	fx.Invoke(func(*Instance) {}),
)

// Instance is the STUN/TURN server.
type Instance struct {
	cfg     Config
	metrics Metrics
	logger  *zap.Logger
	allowed []netip.Prefix
	control *callcontrol.Client
	meter   *callcontrol.Meter
	// sent counts the bytes sent, to the clients and to their peers.
	sent atomic.Uint64
	// keys are the API's, by identifier; nil until it gave them.
	keys atomic.Pointer[map[string]callcontrol.TURNKey]

	// running is the control channel's, ended by cancel.
	running sync.WaitGroup
	cancel  context.CancelFunc

	mu     sync.Mutex
	server *turn.Server
	addr   string
	// tlsAddr and tlsPort are the address of TURN over TLS, empty and 0
	// without it.
	tlsAddr string
	tlsPort int
	// held counts the relays of each user.
	held map[string]int
}

// New creates the STUN/TURN server, which connects to the API with dial. The
// metrics server takes its configuration from the API.
func New(dial callcontrol.Dialer, m Metrics, cfg Config, logger *zap.Logger) (*Instance, error) {
	allowed := make([]netip.Prefix, 0, len(cfg.AllowedPeers))
	for _, raw := range cfg.AllowedPeers {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("invalid allowed peer range %q: %w", raw, err)
		}
		allowed = append(allowed, prefix.Masked())
	}
	i := &Instance{
		cfg:     cfg,
		metrics: m,
		logger:  log.ComponentLogger(logger, "turn"),
		allowed: allowed,
		cancel:  func() {},
		held:    map[string]int{},
	}
	i.meter = callcontrol.NewMeter(i.sent.Load)
	i.control = callcontrol.NewClient(dial, i,
		callcontrol.Identity{Version: version.Semver(), PublicIPs: []string{cfg.PublicIP}}, cfg.Control, logger)
	return i, nil
}

// Start listens on UDP and TCP (the same port), and on TLS when a
// certificate is set, then serves. It connects to the API, and stays
// connected until [Instance.Stop]: relays are refused until the API gave the
// keys.
func (i *Instance) Start(ctx context.Context) error {
	relay := &countedRelays{
		RelayAddressGeneratorPortRange: &turn.RelayAddressGeneratorPortRange{
			RelayAddress: net.ParseIP(i.cfg.PublicIP),
			Address:      i.cfg.RelayAddress,
			MinPort:      i.cfg.RelayPortMin,
			MaxPort:      i.cfg.RelayPortMax,
		},
		sent: &i.sent,
	}
	lc := &net.ListenConfig{}
	udp, tcp, err := listenBoth(ctx, lc, i.cfg.Listen)
	if err != nil {
		return err
	}
	listeners := []turn.ListenerConfig{
		{
			Listener:              &countedListener{Listener: tcp, sent: &i.sent},
			RelayAddressGenerator: relay,
			PermissionHandler:     i.permit,
		},
	}
	tlsPort, tlsAddr := 0, ""
	if i.cfg.TLSCertFile != "" {
		certs := &certLoader{certFile: i.cfg.TLSCertFile, keyFile: i.cfg.TLSKeyFile}
		if _, err = certs.get(nil); err != nil {
			_ = udp.Close()
			_ = tcp.Close()
			return err
		}
		raw, listenErr := lc.Listen(ctx, "tcp", i.cfg.TLSListen)
		if listenErr != nil {
			_ = udp.Close()
			_ = tcp.Close()
			return fmt.Errorf("failed to listen on tls %s: %w", i.cfg.TLSListen, listenErr)
		}
		tlsPort = portOf(raw.Addr())
		tlsAddr = raw.Addr().String()
		listeners = append(listeners, turn.ListenerConfig{
			Listener: tls.NewListener(&countedListener{Listener: raw, sent: &i.sent}, &tls.Config{
				MinVersion:     tls.VersionTLS12,
				GetCertificate: certs.get,
			}),
			RelayAddressGenerator: relay,
			PermissionHandler:     i.permit,
		})
	}
	i.mu.Lock()
	i.tlsAddr, i.tlsPort = tlsAddr, tlsPort
	i.mu.Unlock()
	server, err := turn.NewServer(turn.ServerConfig{
		Realm:         i.cfg.Realm,
		AuthHandler:   i.authenticate,
		QuotaHandler:  i.quota,
		LoggerFactory: loggerFactory{logger: i.logger},
		PacketConnConfigs: []turn.PacketConnConfig{
			{
				PacketConn:            &countedPackets{PacketConn: udp, sent: &i.sent},
				RelayAddressGenerator: relay, PermissionHandler: i.permit,
			},
		},
		ListenerConfigs: listeners,
		EventHandler: turn.EventHandler{
			OnAuth:              i.onAuth,
			OnAllocationCreated: i.onAllocationCreated,
			OnAllocationDeleted: i.onAllocationDeleted,
		},
	})
	if err != nil {
		_ = udp.Close()
		for _, l := range listeners {
			_ = l.Listener.Close()
		}
		return fmt.Errorf("failed to start the TURN server: %w", err)
	}
	i.mu.Lock()
	i.server = server
	i.addr = udp.LocalAddr().String()
	i.mu.Unlock()
	fields := []zap.Field{
		zap.String("address", i.addr), zap.String("public_ip", i.cfg.PublicIP),
		zap.Uint16("relay_port_min", i.cfg.RelayPortMin), zap.Uint16("relay_port_max", i.cfg.RelayPortMax),
	}
	if tlsPort != 0 {
		fields = append(fields, zap.String("tls_address", tlsAddr))
	}
	i.logger.Info("TURN server listening", fields...)
	// Not the start's context, which ends with it.
	running, cancel := context.WithCancel(context.WithoutCancel(ctx))
	i.cancel = cancel
	i.running.Go(func() { i.control.Run(running) })
	return nil
}

// Stop closes the control channel, the listeners and every relay.
func (i *Instance) Stop() error {
	i.cancel()
	i.running.Wait()
	i.mu.Lock()
	server := i.server
	i.server = nil
	i.mu.Unlock()
	if server == nil {
		return nil
	}
	return server.Close()
}

// Addr is the address STUN and TURN are served on, UDP and TCP; empty
// until started.
func (i *Instance) Addr() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.addr
}

// TLSAddr is the address TURN over TLS is served on; empty without a
// certificate, or until started.
func (i *Instance) TLSAddr() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.tlsAddr
}

// Allocations is the number of relays open.
func (i *Instance) Allocations() int {
	i.mu.Lock()
	server := i.server
	i.mu.Unlock()
	if server == nil {
		return 0
	}
	return server.AllocationCount()
}

// newWithHooks bridges its first params (fx.From), then serves while the
// app runs.
func newWithHooks(m Metrics, lc fx.Lifecycle, cfg Config, logger *zap.Logger) (*Instance, error) {
	dial, err := callcontrol.Dial(cfg.ControlURL, cfg.ControlKey)
	if err != nil {
		return nil, err
	}
	i, err := New(dial, m, cfg, logger)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{
		OnStart: i.Start,
		OnStop:  func(context.Context) error { return i.Stop() },
	})
	return i, nil
}

// listenBoth listens on UDP and TCP on one port. A port chosen by the
// system (0) is UDP's, which TCP may already use: another one is tried.
func listenBoth(ctx context.Context, lc *net.ListenConfig, address string) (net.PacketConn, net.Listener, error) {
	host, port, _ := net.SplitHostPort(address)
	attempts := 1
	if port == "0" {
		attempts = 10
	}
	var err error
	for range attempts {
		udp, udpErr := lc.ListenPacket(ctx, "udp", address)
		if udpErr != nil {
			return nil, nil, fmt.Errorf("failed to listen on udp %s: %w", address, udpErr)
		}
		tcp, tcpErr := lc.Listen(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(portOf(udp.LocalAddr()))))
		if tcpErr == nil {
			return udp, tcp, nil
		}
		_ = udp.Close()
		err = tcpErr
	}
	return nil, nil, fmt.Errorf("failed to listen on tcp %s: %w", address, err)
}

// portOf is the port of a listener's address.
func portOf(addr net.Addr) int {
	_, raw, _ := net.SplitHostPort(addr.String())
	port, _ := strconv.Atoi(raw)
	return port
}

// quota refuses a relay to a user who holds UserAllocations already.
func (i *Instance) quota(user, _ string, _ net.Addr) bool {
	i.mu.Lock()
	ok := i.held[user] < i.cfg.UserAllocations
	i.mu.Unlock()
	if !ok {
		AllocationsRefusedTotal.Inc(RefusedQuota)
		i.logger.Info("TURN relay refused: quota reached", zap.String("user", user))
	}
	return ok
}

// permit refuses peers on loopback, private, link-local and other special
// addresses, unless an allowed range holds them: a relay must not reach
// the network the TURN server sits in.
func (i *Instance) permit(_ net.Addr, peer net.IP) bool {
	addr, ok := netip.AddrFromSlice(peer)
	if !ok {
		AllocationsRefusedTotal.Inc(RefusedPeer)
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range i.allowed {
		if prefix.Contains(addr) {
			return true
		}
	}
	if PublicPeer(addr) {
		return true
	}
	AllocationsRefusedTotal.Inc(RefusedPeer)
	return false
}

func (i *Instance) onAuth(_, _ net.Addr, _, username, _, method string, verdict bool) {
	if verdict {
		return
	}
	AllocationsRefusedTotal.Inc(RefusedAuth)
	i.logger.Debug("TURN request refused: bad credentials", zap.String("username", username),
		zap.String("method", method))
}

func (i *Instance) onAllocationCreated(_, dst net.Addr, protocol, user, _ string, _ net.Addr, _ int) {
	i.mu.Lock()
	i.held[user]++
	transport := i.transport(protocol, dst)
	i.mu.Unlock()
	AllocationsActive.Inc(transport)
	AllocationsCreatedTotal.Inc(transport)
}

func (i *Instance) onAllocationDeleted(_, dst net.Addr, protocol, user, _ string) {
	i.mu.Lock()
	if i.held[user]--; i.held[user] <= 0 {
		delete(i.held, user)
	}
	transport := i.transport(protocol, dst)
	i.mu.Unlock()
	AllocationsActive.Dec(transport)
}

// transport names the client's transport: udp, tcp, or tls when it came
// to the TLS port. Called with mu held.
func (i *Instance) transport(protocol string, dst net.Addr) string {
	if !strings.EqualFold(protocol, "tcp") {
		return "udp"
	}
	if tcp, ok := dst.(*net.TCPAddr); ok && i.tlsPort != 0 && tcp.Port == i.tlsPort {
		return "tls"
	}
	return "tcp"
}
