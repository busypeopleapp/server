// Package exporter serves the metrics to Prometheus (pull mode): each
// binary runs a server of its own on the listen address it is given, never
// on the public API. It reads no setting: exportersettings gives them to the
// API servers, and the API to the SFU and TURN servers. See README.md.
package exporter

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics"
)

// Role is which binary serves, told in the logs.
type Role string

const (
	// RoleServer is the API server.
	RoleServer Role = "server"
	// RoleSFU is the SFU server.
	RoleSFU Role = "sfu"
	// RoleTURN is the STUN/TURN server.
	RoleTURN Role = "turn"
)

// Path is where metrics are served, on the metrics listen address.
const Path = "/metrics"

// Module is the fx module of the metrics server of a binary: it serves once
// it is given a configuration ([Instance.Apply]), and stops with the binary.
func Module(role Role) fx.Option {
	return fx.Module("metrics",
		fx.Supply(role),
		fx.Provide(newWithHooks),
	)
}

// Config is how a binary serves its metrics.
type Config struct {
	Enabled bool
	// Listen is where, host:port; not served when empty.
	Listen string
	// AllowedIPs are the IPs and ranges (CIDR) allowed to read the metrics,
	// comma-separated; all when empty.
	AllowedIPs string
	// Token is the bearer token readers must give; none when empty.
	Token string
	// Prefix starts the names of our metrics; none when empty.
	Prefix string
}

// InvalidIPError is returned for an item that is no IP, or no range when it
// looks like one, in a list of IPs.
type InvalidIPError struct {
	Item  string
	Range bool
}

// Error implements [error].
func (e *InvalidIPError) Error() string {
	if e.Range {
		return e.Item + " is not an IP range (CIDR)"
	}
	return e.Item + " is not an IP"
}

// Instance runs a binary's metrics server.
type Instance struct {
	role   Role
	logger *zap.Logger

	mu  sync.Mutex
	srv *http.Server
	// addr is the address given, bound the one listened on.
	addr  string
	bound string
	// toldOff tells "not serving metrics" was logged since the last server.
	toldOff bool
	// access is how requests are checked and served now.
	access atomic.Pointer[access]
}

// New creates a binary's metrics server.
func New(role Role, logger *zap.Logger) *Instance {
	return &Instance{role: role, logger: log.ComponentLogger(logger, "metrics")}
}

// ParseAllowedIPs reads a comma-separated list of IPs and ranges (CIDR): an
// [InvalidIPError] when one is not.
func ParseAllowedIPs(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, &InvalidIPError{Item: item, Range: true}
			}
			out = append(out, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, &InvalidIPError{Item: item}
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

// Apply starts, moves or stops the server, and takes the new access rules
// and prefix. A server that cannot listen is logged, and the binary runs on
// without metrics.
func (i *Instance) Apply(ctx context.Context, cfg Config) {
	i.access.Store(i.newAccess(cfg))
	i.mu.Lock()
	defer i.mu.Unlock()
	want := ""
	if cfg.Enabled {
		want = cfg.Listen
	}
	if want != "" && want == i.addr {
		return
	}
	i.shutdown(ctx)
	if want == "" {
		if !i.toldOff {
			reason := "metrics disabled"
			if cfg.Enabled {
				reason = "no metrics listen address for this server"
			}
			i.logger.Info("not serving metrics: "+reason, zap.String("role", string(i.role)))
			i.toldOff = true
		}
		return
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", want)
	if err != nil {
		i.logger.Error("failed to serve metrics", zap.String("address", want), zap.Error(err))
		return
	}
	i.srv = &http.Server{Handler: i, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second}
	i.addr, i.bound, i.toldOff = want, ln.Addr().String(), false
	go func(srv *http.Server) {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			i.logger.Error("metrics server stopped", zap.Error(serveErr))
		}
	}(i.srv)
	i.logger.Info("serving metrics", zap.String("address", ln.Addr().String()), zap.String("role", string(i.role)))
}

// Addr is the address metrics are served on, empty when they are not.
func (i *Instance) Addr() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.bound
}

// Stop stops the server.
func (i *Instance) Stop(ctx context.Context) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.shutdown(ctx)
}

// ServeHTTP serves the metrics: only GET (or HEAD) /metrics, to the
// allowed IPs (the connection's, never a forwarded one), with the bearer
// token when one is set.
func (i *Instance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a := i.access.Load()
	if a == nil || r.URL.Path != Path {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !a.allows(r.RemoteAddr) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if a.token != "" {
		given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(given), []byte(a.token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	a.handler.ServeHTTP(w, r)
}

// access is how requests are checked and served.
type access struct {
	allowed []netip.Prefix
	token   string
	handler http.Handler
}

// newAccess is how requests are checked and served with a configuration.
func (i *Instance) newAccess(cfg Config) *access {
	allowed, err := ParseAllowedIPs(cfg.AllowedIPs)
	if err != nil {
		// Set values are checked: keep serving, to nobody.
		i.logger.Error("invalid allowed IPs for metrics: nobody is allowed", zap.Error(err))
		allowed = []netip.Prefix{}
	}
	return &access{
		allowed: allowed, token: cfg.Token,
		handler: promhttp.HandlerFor(metrics.Gatherer(cfg.Prefix), promhttp.HandlerOpts{
			ErrorLog: zap.NewStdLog(i.logger), ErrorHandling: promhttp.ContinueOnError,
		}),
	}
}

// allows tells whether a connection's address may read: always when no
// IP is listed (nil); never when the list could not be read (empty).
func (a *access) allows(remote string) bool {
	if a.allowed == nil {
		return true
	}
	addrPort, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := addrPort.Addr().Unmap()
	for _, p := range a.allowed {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// shutdown stops the server, under the lock.
func (i *Instance) shutdown(ctx context.Context) {
	if i.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := i.srv.Shutdown(ctx); err != nil {
		i.logger.Warn("failed to stop the metrics server", zap.Error(err))
	}
	i.logger.Info("stopped serving metrics", zap.String("address", i.bound), zap.String("role", string(i.role)))
	i.srv, i.addr, i.bound = nil, "", ""
}

// newWithHooks creates the metrics server of a binary, stopped with it.
func newWithHooks(lc fx.Lifecycle, role Role, logger *zap.Logger) *Instance {
	i := New(role, logger)
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			metrics.SetLogger(i.logger)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.Stop(ctx)
			return nil
		},
	})
	return i
}
