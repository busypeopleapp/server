package geoip

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
)

// Module is the fx module for the GeoIP.
var Module = fx.Module("geoip",
	fx.Provide(DefaultOptions),
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*broker.Instance),
			new(*settings.Instance),
			new(*storage.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// SettingsCategory is the settings category of the GeoIP.
const SettingsCategory settings.Key = "geoip"

const (
	// SettingsMaxMindAccountID is the MaxMind account ID; with the license
	// key, MaxMind is used instead of Geoacumen.
	// Setting type: string.
	SettingsMaxMindAccountID settings.Key = "maxmind_account_id"
	// SettingsMaxMindLicenseKey is the MaxMind license key.
	// Setting type: string (sensitive).
	SettingsMaxMindLicenseKey settings.Key = "maxmind_license_key"
	// SettingsMaxMindEditionID is the MaxMind database edition downloaded.
	// Setting type: string.
	SettingsMaxMindEditionID settings.Key = "maxmind_edition_id"
)

// Start runs the background loop: the first load and update shortly after
// start, then an update check every check period (every retry period while
// no database is loaded), and on demand ([Instance.Trigger],
// [Instance.TriggerReload]). Stopped by [Instance.Stop].
func (i *Instance) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	i.cancel = cancel
	i.done.Go(func() { i.loop(ctx) })
}

// Stop ends the background loop and waits for it.
func (i *Instance) Stop() {
	if i.cancel != nil {
		i.cancel()
	}
	i.done.Wait()
}

// Trigger asks the background loop to check for an update now.
func (i *Instance) Trigger() {
	select {
	case i.trigger <- struct{}{}:
	default:
	}
}

// TriggerReload asks the background loop to reload the stored database
// now, and to check for an update.
func (i *Instance) TriggerReload() {
	i.reload.Store(true)
	i.Trigger()
}

// handlerSettings and handlerUpdated name the broker handlers.
const (
	handlerSettings = "update the GeoIP database on settings update"
	handlerUpdated  = "reload the GeoIP database"
)

var editionPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func (i *Instance) loop(ctx context.Context) {
	timer := time.NewTimer(i.opts.StartDelay)
	defer timer.Stop()
	i.reload.Store(true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-i.trigger:
		}
		i.run(ctx)
		period := i.opts.CheckPeriod
		if !i.Loaded() {
			period = i.opts.RetryPeriod
		}
		timer.Reset(period)
	}
}

// run reloads when asked or when nothing is loaded, then checks for an
// update.
func (i *Instance) run(ctx context.Context) {
	if i.reload.Swap(false) || !i.Loaded() {
		if err := i.Reload(ctx); err != nil {
			i.logError("failed to load the GeoIP database", err)
		}
	}
	if _, err := i.Update(ctx); err != nil {
		i.logError("failed to update the GeoIP database", err)
	}
}

func (i *Instance) logError(msg string, err error) {
	if errors.Is(err, ErrNoDatabase) || errors.Is(err, storage.ErrNoDefaultStorage) ||
		errors.Is(err, context.Canceled) {
		i.logger.Debug(msg, zap.Error(err))
		return
	}
	i.logger.Warn(msg, zap.Error(err))
}

// registerHooks starts the background loop and listens to the GeoIP
// settings changes and to the databases stored by other instances.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			if err := i.broker.RegisterHandler(handlerSettings, broker.ChannelSettings, messages.TypeSettingUpdated,
				func(_ context.Context, _ pgx.Tx, env *messages.Envelope) error {
					msg, err := messages.FromEnvelope[*messages.SettingUpdated](env)
					if err != nil {
						return err
					}
					if settings.InCategory(msg.Key, SettingsCategory) {
						i.Trigger()
					}
					return nil
				}); err != nil {
				return err
			}
			if err := i.broker.RegisterHandler(handlerUpdated, broker.ChannelSettings, messages.TypeGeoIPUpdated,
				func(context.Context, pgx.Tx, *messages.Envelope) error {
					i.TriggerReload()
					return nil
				}); err != nil {
				return err
			}
			i.Start()
			return nil
		},
		OnStop: func(context.Context) error {
			i.broker.UnregisterHandler(handlerSettings, broker.ChannelSettings, messages.TypeSettingUpdated)
			i.broker.UnregisterHandler(handlerUpdated, broker.ChannelSettings, messages.TypeGeoIPUpdated)
			i.Stop()
			return nil
		},
	})
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key: SettingsCategory,
		Title: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_TITLE_CONTEXT,
			"Geolocation",
		),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Where sessions are signed in from, located from their IP address with a database updated weekly",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsMaxMindAccountID,
			Category: SettingsCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"MaxMind account ID",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"With the license key, locations come from a MaxMind database (city and region). Left empty, the free Geoacumen database is used, which only gives the country.",
			),
		},
		settings.RegisterParams{
			Key:      SettingsMaxMindLicenseKey,
			Category: SettingsCategory,
			Default:  "",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"MaxMind license key",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"License key of the MaxMind account. Left empty, the free Geoacumen database is used, which only gives the country.",
			),
			Sensitive: true,
		},
		settings.RegisterParams{
			Key:      SettingsMaxMindEditionID,
			Category: SettingsCategory,
			Default:  "GeoLite2-City",
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"MaxMind edition",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"MaxMind database downloaded with the account, such as GeoLite2-City, GeoLite2-Country or GeoIP2-City. Unused while the account ID and license key are empty: the free Geoacumen database is used, which only gives the country.",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				edition, _ := value.(string)
				if !editionPattern.MatchString(strings.TrimSpace(edition)) {
					return i18n.DefaultLocale.Errorf("must be a MaxMind edition ID, such as GeoLite2-City")
				}
				return nil
			},
		},
	); err != nil {
		panic(err)
	}
}
