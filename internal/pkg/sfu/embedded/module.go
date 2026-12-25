// Package embedded runs the SFU inside the API server (SFU_EMBEDDED), for
// development and a single small instance: it registers its node by itself,
// and speaks the control protocol within the process.
package embedded

import (
	"context"
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/sfu"
)

const (
	// ResourceID is the REST resource that serves the signaling sockets.
	ResourceID = "sfu"
	// Path is where the API server serves them.
	Path = "/" + ResourceID

	// portsPerDevice are the UDP ports a device takes: one to publish, one
	// to receive.
	portsPerDevice = 2
)

// Module is the fx module of the embedded SFU: its sockets are served by the
// sfu REST resource, and every new call goes to it.
var Module = fx.Module("sfu",
	fx.Provide(sfu.NewConfig),
	fx.Provide(newWithHooks),
	fx.Invoke(func(*sfu.Instance) {}),
)

// URL is the address of the embedded SFU, from the API's public address:
// ws(s)://<api>/sfu.
func URL(publicURL string) string {
	u := strings.TrimSuffix(publicURL, "/")
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	return u + Path
}

// newWithHooks runs the SFU while the app does, without a listener nor a
// metrics server of its own: the API server has them.
func newWithHooks(
	lc fx.Lifecycle, control *callnodes.Control, cfg sfu.Config, restCfg rest.Config, logger *zap.Logger,
) (*sfu.Instance, error) {
	cfg.Embedded = true
	i, err := sfu.New(control.Embedded(URL(restCfg.PublicURL), capacity(cfg)), nil, cfg, logger)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			logger.Info("SFU embedded in the API server", zap.String("path", Path),
				zap.Uint16("udp_port_min", cfg.UDPPortMin), zap.Uint16("udp_port_max", cfg.UDPPortMax))
			i.Start()
			return nil
		},
		OnStop: func(context.Context) error {
			i.Stop()
			return nil
		},
	})
	return i, nil
}

// capacity is how many devices the UDP ports allow.
func capacity(cfg sfu.Config) int32 {
	return max(1, (int32(cfg.UDPPortMax)-int32(cfg.UDPPortMin)+1)/portsPerDevice)
}
