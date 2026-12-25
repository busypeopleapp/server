// Package exportersettings configures the metrics server of a binary that
// reads the instance settings (category metrics), and follows their changes.
// See README.md of the exporter.
package exportersettings

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics/exporter"
	"busypeople.tech/server/internal/pkg/settings"
)

// Module is the fx module of the metrics server of a binary, configured by
// the instance settings.
func Module(role exporter.Role) fx.Option {
	return fx.Options(
		exporter.Module(role),
		fx.Module("metrics.settings",
			fx.Provide(fx.Annotate(New, fx.From(
				new(*settings.Instance), new(*broker.Instance), new(*exporter.Instance),
			))),
			fx.Invoke(registerHooks),
		),
	)
}

// Instance gives the metrics settings to the metrics server of a binary.
type Instance struct {
	settings Settings
	broker   Broker
	exporter Exporter
	role     exporter.Role
	logger   *zap.Logger
}

// New creates what configures a binary's metrics server. Bridged (fx.From)
// params come first so the annotation maps them positionally.
func New(s Settings, b Broker, e Exporter, role exporter.Role, logger *zap.Logger) *Instance {
	return &Instance{settings: s, broker: b, exporter: e, role: role, logger: log.ComponentLogger(logger, "metrics")}
}

// Reload reads the settings, fresh, and applies them.
func (i *Instance) Reload(ctx context.Context) error {
	listen, ok := listenSetting[i.role]
	if !ok {
		return fmt.Errorf("unknown metrics role %q", i.role)
	}
	cfg, err := Read(ctx, i.settings, listen)
	if err != nil {
		return err
	}
	i.exporter.Apply(ctx, cfg)
	return nil
}

// Read reads the metrics settings, fresh, with the listen address of one of
// the settings.
func Read(ctx context.Context, s Settings, listen settings.Key) (exporter.Config, error) {
	var (
		cfg exporter.Config
		err error
	)
	if cfg.Enabled, err = s.GetBool(ctx, SettingsCategory, SettingEnabled, true); err != nil {
		return cfg, fmt.Errorf("failed to read whether metrics are enabled: %w", err)
	}
	for _, setting := range []struct {
		key   settings.Key
		value *string
	}{
		{listen, &cfg.Listen},
		{SettingAllowedIPs, &cfg.AllowedIPs},
		{SettingToken, &cfg.Token},
		{SettingPrefix, &cfg.Prefix},
	} {
		if *setting.value, err = s.GetString(ctx, SettingsCategory, setting.key, true); err != nil {
			return cfg, fmt.Errorf("failed to read the metrics setting %s: %w", setting.key, err)
		}
	}
	return cfg, nil
}

// listenSetting is the listen address setting of each role that reads the
// instance settings.
//
//nolint:exhaustive // the SFU gets its metrics settings from the API
var listenSetting = map[exporter.Role]settings.Key{
	exporter.RoleServer: SettingServerListen,
	exporter.RoleTURN:   SettingTURNListen,
}

// settingsHandler is the name of the handler following the settings.
const settingsHandler = "reload metrics on settings update"

// registerHooks configures the server when the binary starts, and follows
// the settings until it stops.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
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
		OnStop: func(context.Context) error {
			i.broker.UnregisterHandler(settingsHandler, broker.ChannelSettings, messages.TypeSettingUpdated)
			return nil
		},
	})
}
