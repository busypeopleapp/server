package healthsettings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
)

const (
	// SettingsCategory is the instance settings category of the health
	// checks.
	SettingsCategory settings.Key = "health"
	// SettingsTimeout is how long a check may run.
	// Setting type: [time.Duration].
	SettingsTimeout settings.Key = "timeout"
	// SettingsCacheTTL is how long a report is served again.
	// Setting type: [time.Duration].
	SettingsCacheTTL settings.Key = "cache_ttl"
	// SettingsDBPingTimeout is how long a database ping may take.
	// Setting type: [time.Duration].
	SettingsDBPingTimeout settings.Key = "db.ping_timeout"
	// SettingsDBSlowPing is the database ping latency past which it is
	// yellow.
	// Setting type: [time.Duration].
	SettingsDBSlowPing settings.Key = "db.slow_ping"
	// SettingsDBBusyPool is the percentage of a database pool's connections
	// in use past which the database is yellow.
	// Setting type: uint8.
	SettingsDBBusyPool settings.Key = "db.busy_pool"
	// SettingsCacheSlowPing is the cache ping latency past which it is
	// yellow.
	// Setting type: [time.Duration].
	SettingsCacheSlowPing settings.Key = "cachestore.slow_ping"
	// SettingsOutboxMaxAge is the age of the oldest outbox message past
	// which the outbox is late.
	// Setting type: [time.Duration].
	SettingsOutboxMaxAge settings.Key = "broker.outbox_max_age"
	// SettingsStorageCacheTTL is how long the storages' health is served
	// again.
	// Setting type: [time.Duration].
	SettingsStorageCacheTTL settings.Key = "storage.cache_ttl"
	// SettingsMailsMaxAge is the age of the oldest mail waiting past which
	// mails are late.
	// Setting type: [time.Duration].
	SettingsMailsMaxAge settings.Key = "mailing.max_age"
)

// The settings' default values, also used when a setting cannot be read.
const (
	defaultTimeout         = 2 * time.Second
	defaultCacheTTL        = 2 * time.Second
	defaultDBPingTimeout   = time.Second
	defaultDBSlowPing      = 500 * time.Millisecond
	defaultDBBusyPool      = uint8(80)
	defaultCacheSlowPing   = 200 * time.Millisecond
	defaultOutboxMaxAge    = time.Minute
	defaultStorageCacheTTL = 30 * time.Second
	defaultMailsMaxAge     = 5 * time.Minute
)

// between validates a duration from lowest to highest, both included.
func between(lowest, highest time.Duration) func(context.Context, *settings.Instance, any) error {
	return func(_ context.Context, _ *settings.Instance, value any) error {
		d, ok := value.(time.Duration)
		if !ok || d < lowest || d > highest {
			return fmt.Errorf("value must be a duration from %s to %s", lowest, highest)
		}
		return nil
	}
}

// errPercent is returned for a percentage out of bounds.
var errPercent = errors.New("value must be a percentage from 1 to 100")

// percent validates a percentage from 1 to 100.
func percent(_ context.Context, _ *settings.Instance, value any) error {
	p, ok := value.(uint8)
	if !ok || p < 1 || p > 100 {
		return errPercent
	}
	return nil
}

// registerCheckerSettings registers the settings of the checker.
func registerCheckerSettings() {
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsTimeout,
			Category: SettingsCategory,
			Default:  defaultTimeout,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Check timeout"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How long a check may run, from 100 milliseconds to 30 seconds: past it, it is red",
			),
			Validator: between(100*time.Millisecond, 30*time.Second),
		},
		settings.RegisterParams{
			Key:      SettingsCacheTTL,
			Category: SettingsCategory,
			Default:  defaultCacheTTL,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Report lifetime"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How long a report is served again instead of running the checks, up to 1 minute; 0 runs them on each request",
			),
			Validator: between(0, time.Minute),
		},
	); err != nil {
		panic(err)
	}
}

// registerModulesSettings registers the settings of the modules' checks.
func registerModulesSettings() {
	if err := settings.Register(
		settings.RegisterParams{
			Key:      SettingsDBPingTimeout,
			Category: SettingsCategory,
			Default:  defaultDBPingTimeout,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Database ping timeout"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How long a database ping may take, from 10 milliseconds to 30 seconds: past it, the database is down, or saturated when its pool has no free connection",
			),
			Validator: between(10*time.Millisecond, 30*time.Second),
		},
		settings.RegisterParams{
			Key:      SettingsDBSlowPing,
			Category: SettingsCategory,
			Default:  defaultDBSlowPing,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Slow database ping"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Database ping latency past which the database is yellow, from 1 millisecond to 30 seconds",
			),
			Validator: between(time.Millisecond, 30*time.Second),
		},
		settings.RegisterParams{
			Key:      SettingsDBBusyPool,
			Category: SettingsCategory,
			Default:  defaultDBBusyPool,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Busy database pool"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Percentage of a database pool's connections in use past which the database is yellow, from 1 to 100",
			),
			Validator: percent,
		},
		settings.RegisterParams{
			Key:      SettingsCacheSlowPing,
			Category: SettingsCategory,
			Default:  defaultCacheSlowPing,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Slow cache ping"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Cache ping latency past which the cache is yellow, from 1 millisecond to 30 seconds",
			),
			Validator: between(time.Millisecond, 30*time.Second),
		},
		settings.RegisterParams{
			Key:      SettingsOutboxMaxAge,
			Category: SettingsCategory,
			Default:  defaultOutboxMaxAge,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Late broker outbox"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Age of the oldest message waiting in the broker's outbox past which the outbox is late, from 1 second to 24 hours",
			),
			Validator: between(time.Second, 24*time.Hour),
		},
		settings.RegisterParams{
			Key:      SettingsStorageCacheTTL,
			Category: SettingsCategory,
			Default:  defaultStorageCacheTTL,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Storages check lifetime"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"How long the storages' health is served again instead of probing them, up to 1 hour; 0 probes them on each check",
			),
			Validator: between(0, time.Hour),
		},
		settings.RegisterParams{
			Key:      SettingsMailsMaxAge,
			Category: SettingsCategory,
			Default:  defaultMailsMaxAge,
			Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Late mails"),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Age of the oldest mail waiting to be sent past which mails are late, from 1 second to 24 hours",
			),
			Validator: between(time.Second, 24*time.Hour),
		},
	); err != nil {
		panic(err)
	}
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   SettingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Health checks"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Timeouts and thresholds of the checks behind the readiness route",
		),
	}); err != nil {
		panic(err)
	}
	registerCheckerSettings()
	registerModulesSettings()
}
