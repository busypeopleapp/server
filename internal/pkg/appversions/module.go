package appversions

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
)

// handlerSettings names the handler of the setting changes.
const handlerSettings = "appversions_settings"

// Module is the fx module for the appversions.
var Module = fx.Module("appversions",
	fx.Provide(fx.Annotate(
		newWithFloors,
		fx.From(new(*broker.Instance), new(*settings.Instance)),
	)),
	fx.Invoke(registerHooks),
)

// newWithFloors returns the instance over the code's [Floors].
func newWithFloors(b Broker, s Settings, logger *zap.Logger) *Instance {
	return New(b, s, Floors, logger)
}

// registerHooks drops the cached minimums when a setting of
// [SettingsCategory] changes, on any server of the instance.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			return i.broker.RegisterHandler(handlerSettings, broker.ChannelSettings, messages.TypeSettingUpdated,
				func(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
					msg, err := messages.FromEnvelope[*messages.SettingUpdated](env)
					if err != nil {
						return err
					}
					if settings.InCategory(msg.Key, SettingsCategory) {
						i.Invalidate()
					}
					return nil
				})
		},
		OnStop: func(context.Context) error {
			i.broker.UnregisterHandler(handlerSettings, broker.ChannelSettings, messages.TypeSettingUpdated)
			return nil
		},
	})
}
