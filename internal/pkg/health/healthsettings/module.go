// Package healthsettings holds the durations of the health checks (their
// timeouts, latency thresholds and cache lifetimes) as instance settings,
// and gives them to the checks. It is apart from the health package and the
// modules' checks because settings depends on db, cachestore and broker,
// which register checks: reading settings from them would make a cycle.
package healthsettings

import (
	"context"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
)

// Module is the fx module for the health settings: it gives them to the
// checker and to each module's check.
var Module = fx.Module("health/settings",
	fx.Provide(fx.Annotate(
		newInstance,
		fx.From(new(*settings.Instance)),
		// One fx.As per interface: the types of a single fx.As go to the
		// constructor's results in order.
		fx.As(fx.Self()),
		fx.As(new(health.Settings)),
		fx.As(new(db.HealthSettings)),
		fx.As(new(cachestore.HealthSettings)),
		fx.As(new(broker.HealthSettings)),
		fx.As(new(storage.HealthSettings)),
		fx.As(new(mailing.HealthSettings)),
	)),
)

// Instance reads the health settings.
type Instance struct {
	logger   *zap.Logger
	settings Settings
}

// New creates the health settings reader.
func New(settingsH Settings, logger *zap.Logger) *Instance {
	return &Instance{logger: logger, settings: settingsH}
}

// Timeout is how long a check may run: past it, it is red.
func (i *Instance) Timeout(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsTimeout, defaultTimeout)
}

// CacheTTL is how long a report is served again; 0 runs the checks each
// time.
func (i *Instance) CacheTTL(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsCacheTTL, defaultCacheTTL)
}

// DBPingTimeout is how long a database ping may take before the database
// is down, or saturated when its pool has no free connection.
func (i *Instance) DBPingTimeout(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsDBPingTimeout, defaultDBPingTimeout)
}

// DBSlowPing is the database ping latency past which it is yellow.
func (i *Instance) DBSlowPing(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsDBSlowPing, defaultDBSlowPing)
}

// DBBusyPool is the share of a database pool's connections in use, from 0
// to 1, past which the database is yellow.
func (i *Instance) DBBusyPool(ctx context.Context) float64 {
	percent, err := i.settings.GetUint8(ctx, SettingsCategory, SettingsDBBusyPool)
	if err != nil {
		i.unreadable(SettingsDBBusyPool, defaultDBBusyPool, err)
		percent = defaultDBBusyPool
	}
	return float64(percent) / 100 //nolint:mnd // A percentage.
}

// CacheSlowPing is the cache ping latency past which it is yellow.
func (i *Instance) CacheSlowPing(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsCacheSlowPing, defaultCacheSlowPing)
}

// OutboxMaxAge is the age of the oldest message waiting in the broker's
// outbox past which it is late.
func (i *Instance) OutboxMaxAge(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsOutboxMaxAge, defaultOutboxMaxAge)
}

// StorageCacheTTL is how long the storages' health is served again.
func (i *Instance) StorageCacheTTL(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsStorageCacheTTL, defaultStorageCacheTTL)
}

// MailsMaxAge is the age of the oldest mail waiting to be sent past which
// mails are late.
func (i *Instance) MailsMaxAge(ctx context.Context) time.Duration {
	return i.get(ctx, SettingsMailsMaxAge, defaultMailsMaxAge)
}

// get reads a setting, or its default when it cannot be read: the checks
// must still run when the settings' database or cache fails, as they are
// what tells it.
func (i *Instance) get(ctx context.Context, key settings.Key, def time.Duration) time.Duration {
	d, err := i.settings.GetDuration(ctx, SettingsCategory, key)
	if err != nil {
		i.unreadable(key, def, err)
		return def
	}
	return d
}

// unreadable logs a setting that cannot be read, and the default used.
func (i *Instance) unreadable(key settings.Key, def any, err error) {
	i.logger.Debug("health setting unreadable, default used",
		zap.String("key", string(key)),
		zap.Any("default", def),
		zap.Error(err),
	)
}

// newInstance builds the health settings reader.
func newInstance(settingsH Settings, logger *zap.Logger) *Instance {
	return New(settingsH, log.ComponentLogger(logger, "health", "settings"))
}
