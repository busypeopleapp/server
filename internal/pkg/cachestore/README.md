# cachestore

Redis-backed cache layer with automatic health monitoring.

## Overview

The `cachestore` package provides a JSON-serialized cache on top of Redis. It gracefully degrades when Redis is unavailable — reads return cache misses and writes become no-ops. A heartbeat goroutine monitors connectivity and toggles online/offline state automatically.

## Architecture

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
Set/Get/Delete/Exists/TTL ──► Redis (JSON-serialized)

Incr(key, ttl, delta) ──► Lua: INCRBY key delta, PEXPIRE key ttl if it has no expiry ──► return count

Once(key, fn)         ──► check cache ──► miss ──► call fn ──► cache result
                                       │
                                        ──► hit  ──► return cached value
```

</details>

All keys are slugified and optionally prefixed (`prefix:key`). List keys use a `prefix:lists:key` format.

## Core operations

| Method          | Description                                                                                                                                                                                                                                                     |
|-----------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Set`           | JSON-serializes and stores a value with a TTL                                                                                                                                                                                                                   |
| `Get`           | Retrieves and JSON-deserializes a value into a pointer                                                                                                                                                                                                          |
| `Delete`        | Removes a key                                                                                                                                                                                                                                                   |
| `DeleteMany`    | Removes keys in one round trip (a pipeline of `DEL`)                                                                                                                                                                                                            |
| `Exists`        | Checks if a key exists                                                                                                                                                                                                                                          |
| `TTL`           | Returns the remaining time-to-live of a key (0 when offline/missing)                                                                                                                                                                                            |
| `Incr`          | Increments a counter by delta (default 1) over a fixed window: one Lua script runs `INCRBY` and, when the key has no expiry, sets it to the TTL. Later increments never push the expiry back, and no key is left without one (a TTL of 0 or less is one second) |
| `Once`          | Cache-through: returns cached value on hit, calls `fn` on miss                                                                                                                                                                                                  |
| `ListPush`      | Pushes values to a Redis list                                                                                                                                                                                                                                   |
| `ListPopValues` | Atomically renames and drains a list for batch processing                                                                                                                                                                                                       |

### Once

`Once` is the primary read pattern. It checks the cache first, and on a miss calls the provided function, caches the result, and returns it. An optional `forceRefresh` parameter bypasses the cache lookup.

```go
var user *repository.User
err := store.Once(ctx, "user:abc", &user, 10*time.Minute, func(ctx context.Context) (any, error) {
    return queries.GetUserByID(ctx, id)
})
```

## Offline behavior

When Redis is unavailable:

- `Set`, `Delete`, `DeleteMany` — no-op
- `Get`, `Exists`, `TTL`, `Incr` — return cache miss / false / zero
- `Once` — calls `fn` directly (no caching)
- `ListPush`, `ListPopValues` — return `ErrOffline`

## Heartbeat

The heartbeat pings Redis at a configurable interval. On success, the store goes online; on failure, it goes offline. This allows the application to keep running without Redis and recover automatically when it comes back.

## Metrics

The [metrics](../metrics/README.md) of the store, declared in [metrics.go](metrics.go) (`bp_cachestore_ops_...`). Operations skipped because the store is offline are not counted.

| Metric             | Type      | Labels         | Description                                                                                                                                                                                                                                                                                                |
|--------------------|-----------|----------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `total`            | counter   | `op`, `result` | Operations by `op` (`get`, `set`, `delete`, `delete_many`, `exists`, `ttl`, `incr`, `once`, `list_push`, `list_pop`) and result: `hit` or `miss` (`get`, `exists`, `once`), `ok`, `error`. `once` counts its read of Redis only (an `error` is Redis failing, not the loader); the value it then stores counts as a `set` |
| `duration_seconds` | histogram | `op`           | Time an operation takes on Redis (for `once`, its read, without the loader)                                                                                                                                                                                                                                |
| `up`               | gauge     |                | 1 while the store is online (its heartbeat reaches Redis), 0 otherwise                                                                                                                                                                                                                                     |

## Configuration

| Env var                    | Type   | Default          | Description                     |
|----------------------------|--------|------------------|---------------------------------|
| `REDIS_ENABLED`            | bool   | `false`          | Enable the cache store          |
| `REDIS_ADDRESS`            | string | `127.0.0.1:6379` | Redis server address            |
| `REDIS_DB`                 | int    | `0`              | Redis database index (0–16)     |
| `REDIS_PREFIX`             | string | —                | Key prefix (slugified)          |
| `REDIS_HEARTBEAT_INTERVAL` | uint16 | `5`              | Health check interval (seconds) |

## Health check

`CheckHealth`, registered as the `cachestore` check of the [readiness](../health/README.md), pings the cache. The server works without it, so the cache is never red. The slow ping is the [health setting](../health/healthsettings/README.md) `health.cachestore.slow_ping`, 200 ms by default:

| Status   | When                                                                      |
|----------|---------------------------------------------------------------------------|
| `green`  | It answers, or it is disabled (`REDIS_ENABLED`)                           |
| `yellow` | It does not answer, answers in the slow ping or more, or is not connected |

## fx integration

```go
fx.New(
    cachestore.Module,
    // ...
)
```

The module provides a `Storer` interface. On start, it connects to Redis (if enabled), sets the key prefix, and starts the heartbeat. On stop, it stops the heartbeat and marks the store as offline.
