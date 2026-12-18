# healthsettings

The durations and thresholds of the [health checks](../README.md) (timeouts, latency thresholds, cache lifetimes, the database pool usage), as instance settings of the `health` category.

## Overview

`settings` depends on `db`, `cachestore` and `broker`, which register health checks: they cannot read settings themselves. This package declares the settings and gives them to the checker and to each module's check through the small interface the module declares (`health.Settings`, `db.HealthSettings`, `cachestore.HealthSettings`, `broker.HealthSettings`, `storage.HealthSettings`, `mailing.HealthSettings`).

Each getter reads its setting (cached by [settings](../../settings/README.md)). A setting that cannot be read, when the database or the cache fails, takes its default and is logged at debug level: the checks must still run, as they are what tells the failure.

## Settings

| Key                            | Default | Bounds        | Description                                                                                                         |
|--------------------------------|---------|---------------|---------------------------------------------------------------------------------------------------------------------|
| `health.timeout`               | 2 s     | 100 ms – 30 s | How long a check may run: past it, it is red                                                                        |
| `health.cache_ttl`             | 2 s     | 0 – 1 min     | How long a report is served again instead of running the checks; 0 runs them on each request                        |
| `health.db.ping_timeout`       | 1 s     | 10 ms – 30 s  | How long a database ping may take: past it, the database is down, or saturated when its pool has no free connection |
| `health.db.slow_ping`          | 500 ms  | 1 ms – 30 s   | Database ping latency past which it is yellow                                                                       |
| `health.db.busy_pool`          | 80 %    | 1 – 100       | Percentage of a database pool's connections in use past which the database is yellow (a `uint8`)                    |
| `health.cachestore.slow_ping`  | 200 ms  | 1 ms – 30 s   | Cache ping latency past which it is yellow                                                                          |
| `health.broker.outbox_max_age` | 1 min   | 1 s – 24 h    | Age of the oldest message waiting in the broker's outbox past which the outbox is late                              |
| `health.storage.cache_ttl`     | 30 s    | 0 – 1 h       | How long the storages' health is served again instead of probing them; 0 probes them on each check                  |
| `health.mailing.max_age`       | 5 min   | 1 s – 24 h    | Age of the oldest mail waiting to be sent past which mails are late                                                 |

## Dependencies

| Dependency    | Description                                                                       |
|---------------|-----------------------------------------------------------------------------------|
| `Settings`    | `GetDuration`, from [`settings`](../../settings/README.md) (`*settings.Instance`) |
| `*zap.Logger` | Settings that cannot be read                                                      |

## fx integration

```go
fx.New(
	healthsettings.Module, // provides *healthsettings.Instance as health.Settings, db.HealthSettings, ...
	// ...
)
```
