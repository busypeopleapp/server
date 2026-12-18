// Package turn is the STUN/TURN server of calls, on pion/turn: it lets
// call devices find their public address, and relays their media when
// they cannot reach the SFU directly. It accepts the short-lived TURN REST
// credentials the API hands out (chats.TURNCredentials). See README.md.
package turn

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // TURN REST credentials are HMAC-SHA1
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/turn/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

// Reasons a request is refused, in the refused_total metric.
const (
	RefusedAuth  = "auth"
	RefusedQuota = "quota"
	RefusedPeer  = "peer"
)

// ErrNoSecret is returned when calls.turn_secret is empty: no credential
// can be checked.
var ErrNoSecret = errors.New("calls.turn_secret is empty")

// Module is the fx module of the STUN/TURN server.
var Module = fx.Module("turn",
	fx.Provide(newConfig),
	fx.Provide(fx.Annotate(
		newWithHooks,
		fx.From(new(*settings.Instance)),
	)),
	fx.Invoke(func(*Instance) {}),
)

// Instance is the STUN/TURN server.
type Instance struct {
	cfg      Config
	settings Settings
	logger   *zap.Logger
	allowed  []netip.Prefix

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

// New creates the STUN/TURN server. Bridged (fx.From) params come first.
func New(sts Settings, cfg Config, logger *zap.Logger) (*Instance, error) {
	allowed := make([]netip.Prefix, 0, len(cfg.AllowedPeers))
	for _, raw := range cfg.AllowedPeers {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("invalid allowed peer range %q: %w", raw, err)
		}
		allowed = append(allowed, prefix.Masked())
	}
	return &Instance{
		cfg:      cfg,
		settings: sts,
		logger:   log.ComponentLogger(logger, "turn"),
		allowed:  allowed,
		held:     map[string]int{},
	}, nil
}

// Start listens on UDP and TCP (the same port), and on TLS when a
// certificate is set, then serves.
func (i *Instance) Start(ctx context.Context) error {
	relay := &turn.RelayAddressGeneratorPortRange{
		RelayAddress: net.ParseIP(i.cfg.PublicIP),
		Address:      i.cfg.RelayAddress,
		MinPort:      i.cfg.RelayPortMin,
		MaxPort:      i.cfg.RelayPortMax,
	}
	lc := &net.ListenConfig{}
	udp, tcp, err := listenBoth(ctx, lc, i.cfg.Listen)
	if err != nil {
		return err
	}
	listeners := []turn.ListenerConfig{
		{Listener: tcp, RelayAddressGenerator: relay, PermissionHandler: i.permit},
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
			Listener: tls.NewListener(raw, &tls.Config{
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
			{PacketConn: udp, RelayAddressGenerator: relay, PermissionHandler: i.permit},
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
	return nil
}

// Stop closes the listeners and every relay.
func (i *Instance) Stop() error {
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
func newWithHooks(sts Settings, lc fx.Lifecycle, cfg Config, logger *zap.Logger) (*Instance, error) {
	i, err := New(sts, cfg, logger)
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

// authenticate checks TURN REST credentials: the username is
// `<expiry unix time>:<user id>`, the password the base64 HMAC-SHA1 of
// the username with calls.turn_secret. It returns the user id, for the
// quota, and the key pion checks the request's integrity with.
func (i *Instance) authenticate(ra *turn.RequestAttributes) (string, []byte, bool) {
	expiry, user, ok := strings.Cut(ra.Username, ":")
	if !ok || user == "" {
		return "", nil, false
	}
	unix, err := strconv.ParseInt(expiry, 10, 64)
	if err != nil || time.Unix(unix, 0).Before(time.Now()) {
		return "", nil, false
	}
	secret, err := i.secret()
	if err != nil {
		i.logger.Error("failed to read the TURN secret", zap.Error(err))
		return "", nil, false
	}
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(ra.Username))
	password := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	return user, turn.GenerateAuthKey(ra.Username, ra.Realm, password), true
}

// secret reads calls.turn_secret.
func (i *Instance) secret() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	secret, err := i.settings.GetString(ctx, chats.SettingsCategory, chats.SettingsCallTURNSecret)
	if err != nil {
		return "", err
	}
	if secret == "" {
		return "", ErrNoSecret
	}
	return secret, nil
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
