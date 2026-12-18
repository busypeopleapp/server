// Package exporter serves the metrics to Prometheus (pull mode): each
// binary runs a server of its own on the listen address the instance
// settings give it, never on the public API. See README.md.
package exporter

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/internal/pkg/settings"
)

// Role is which binary serves: it picks the listen address setting.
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

// Module is the fx module of the metrics server of a binary.
func Module(role Role) fx.Option {
	return fx.Module("metrics",
		fx.Supply(role),
		fx.Provide(fx.Annotate(
			New,
			fx.From(new(*settings.Instance), new(*broker.Instance)),
		)),
		fx.Invoke(registerHooks),
	)
}

// Instance runs a binary's metrics server, as the settings say.
type Instance struct {
	settings Settings
	broker   Broker
	role     Role
	logger   *zap.Logger

	mu  sync.Mutex
	srv *http.Server
	// addr is the address set, bound the one listened on.
	addr  string
	bound string
	// toldOff tells "not serving metrics" was logged since the last server.
	toldOff bool
	// access is how requests are checked and served now.
	access atomic.Pointer[access]
}

// New creates a binary's metrics server. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(s Settings, b Broker, role Role, logger *zap.Logger) *Instance {
	return &Instance{settings: s, broker: b, role: role, logger: log.ComponentLogger(logger, "metrics")}
}

// Reload applies the settings: it starts, moves or stops the server, and
// takes the new access rules and prefix. A server that cannot listen is
// logged, and the binary runs on without metrics.
func (i *Instance) Reload(ctx context.Context) error {
	cfg, err := i.read(ctx)
	if err != nil {
		return err
	}
	i.access.Store(cfg.access)
	i.mu.Lock()
	defer i.mu.Unlock()
	want := ""
	if cfg.enabled {
		want = cfg.listen
	}
	if want != "" && want == i.addr {
		return nil
	}
	i.shutdown(ctx)
	if want == "" {
		if !i.toldOff {
			reason := "metrics disabled"
			if cfg.enabled {
				reason = "no metrics listen address for this server"
			}
			i.logger.Info("not serving metrics: "+reason, zap.String("role", string(i.role)))
			i.toldOff = true
		}
		return nil
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", want)
	if err != nil {
		i.logger.Error("failed to serve metrics", zap.String("address", want), zap.Error(err))
		return nil
	}
	i.srv = &http.Server{Handler: i, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second}
	i.addr, i.bound, i.toldOff = want, ln.Addr().String(), false
	go func(srv *http.Server) {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			i.logger.Error("metrics server stopped", zap.Error(serveErr))
		}
	}(i.srv)
	i.logger.Info("serving metrics", zap.String("address", ln.Addr().String()), zap.String("role", string(i.role)))
	return nil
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

// config is what the settings say.
type config struct {
	enabled bool
	listen  string
	access  *access
}

// access is how requests are checked and served.
type access struct {
	allowed []netip.Prefix
	token   string
	handler http.Handler
}

// listenSetting is the listen address setting of each role.
var listenSetting = map[Role]settings.Key{
	RoleServer: SettingServerListen,
	RoleSFU:    SettingSFUListen,
	RoleTURN:   SettingTURNListen,
}

// read reads the settings, fresh.
func (i *Instance) read(ctx context.Context) (config, error) {
	key, ok := listenSetting[i.role]
	if !ok {
		return config{}, fmt.Errorf("unknown metrics role %q", i.role)
	}
	enabled, err := i.settings.GetBool(ctx, SettingsCategory, SettingEnabled, true)
	if err != nil {
		return config{}, fmt.Errorf("failed to read whether metrics are enabled: %w", err)
	}
	var values [4]string
	for k, name := range []settings.Key{key, SettingAllowedIPs, SettingToken, SettingPrefix} {
		if values[k], err = i.settings.GetString(ctx, SettingsCategory, name, true); err != nil {
			return config{}, fmt.Errorf("failed to read the metrics setting %s: %w", name, err)
		}
	}
	allowed, err := ParseAllowedIPs(values[1])
	if err != nil {
		// Set values are checked: keep serving, to nobody.
		i.logger.Error("invalid allowed IPs for metrics: nobody is allowed", zap.Error(err))
		allowed = []netip.Prefix{}
	}
	return config{enabled: enabled, listen: values[0], access: &access{
		allowed: allowed, token: values[2],
		handler: promhttp.HandlerFor(metrics.Gatherer(values[3]), promhttp.HandlerOpts{
			ErrorLog: zap.NewStdLog(i.logger), ErrorHandling: promhttp.ContinueOnError,
		}),
	}}, nil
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

// settingsHandler is the name of the handler following the settings.
const settingsHandler = "reload metrics on settings update"

// registerHooks starts the server with the binary, follows the settings,
// and stops it with the binary.
func registerHooks(lc fx.Lifecycle, i *Instance, logger *zap.Logger) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			metrics.SetLogger(log.ComponentLogger(logger, "metrics"))
			if err := i.Reload(ctx); err != nil {
				i.logger.Error("failed to start metrics", zap.Error(err))
			}
			return i.broker.RegisterHandler(settingsHandler, broker.ChannelSettings, messages.TypeSettingUpdated,
				func(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
					msg, err := messages.FromEnvelope[*messages.SettingUpdated](env)
					if err != nil {
						return err
					}
					if !settings.InCategory(msg.Key, SettingsCategory) {
						return nil
					}
					if err = i.Reload(ctx); err != nil {
						i.logger.Warn("failed to apply the metrics settings", zap.Error(err))
					}
					return nil
				})
		},
		OnStop: func(ctx context.Context) error {
			i.broker.UnregisterHandler(settingsHandler, broker.ChannelSettings, messages.TypeSettingUpdated)
			i.Stop(ctx)
			return nil
		},
	})
}
