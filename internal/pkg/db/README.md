# db

PostgreSQL connection management with read/write split and pgtype conversion helpers.

## Overview

The `db` package manages PostgreSQL connections using `pgxpool` with separate read and write pools. It exposes a `Handler` interface for the rest of the application and provides type-safe conversion helpers between Go types and `pgtype` structs.

## Architecture

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
Handler (interface)
├── Read()  → Driver → GetConn()       → raw Querier (pgxpool)
│                    → GetRepository()  → sqlc-generated TXQuerier
└── Write() → Driver → GetConn()       → raw Querier (pgxpool)
                     → GetRepository()  → sqlc-generated TXQuerier
```

</details>

## Configuration

Configuration is read from environment variables with the `DB` prefix via `config.Parse[Config]("DB")`. Separate read and write pools are configured independently with `DB_READ_*` and `DB_WRITE_*` prefixes.

| Variable                                   | Type     | Default                              | Validation    | Description                   |
|--------------------------------------------|----------|--------------------------------------|---------------|-------------------------------|
| `DB_{READ,WRITE}_DSN`                      | `string` | `host=localhost user=busypeople ...` | —             | PostgreSQL connection string  |
| `DB_{READ,WRITE}_MAX_CONNECTIONS`          | `int32`  | `10`                                 | 1–1000        | Maximum pool size             |
| `DB_{READ,WRITE}_MAX_CONNECTIONS_LIFETIME` | `int32`  | `3600000`                            | 1000–86400000 | Connection max lifetime in ms |
| `DB_{READ,WRITE}_CONNECTION_TIMEOUT`       | `int32`  | `5000`                               | 10–60000      | Connection timeout in ms      |

## Interfaces

| Interface | Description                                                                       |
|-----------|-----------------------------------------------------------------------------------|
| `Handler` | Top-level: `Read()` and `Write()` return a `Driver`                               |
| `Driver`  | `GetConn()` returns a raw `Querier`, `GetRepository()` returns a sqlc `TXQuerier` |
| `Querier` | Low-level: `Begin`, `Exec`, `Query`, `QueryRow`                                   |

## Error helpers

| Function                               | Description                                                                                                      |
|----------------------------------------|------------------------------------------------------------------------------------------------------------------|
| `Error(cause)`                         | `ErrDB`, returned once the cause is logged; also matches `context.Canceled` when the cause is a canceled context |
| `IsErrNotFound(err)`                   | Checks for `pgx.ErrNoRows`                                                                                       |
| `IsErrTxClosed(err)`                   | Checks for `pgx.ErrTxClosed`                                                                                     |
| `IsUniqueViolation(err)`               | Checks for PostgreSQL unique constraint violation                                                                |
| `IsUniqueViolationOn(err, constraint)` | Checks for a unique violation of that constraint or unique index                                                 |
| `IsForeignKeyViolation(err)`           | Checks for PostgreSQL foreign-key violation                                                                      |

Modules log a failed query's cause, then return `db.Error(err)` rather than `db.ErrDB`. When the client left, the cause is a canceled context: the returned error still reads and matches as `ErrDB`, but also as `context.Canceled`, so a caller logging it again (the auth middleware, a handler) is written at debug level by the logger's `CanceledCore`, like the cause was. An exceeded deadline (a timeout) is plain `ErrDB` and keeps its level.

## Text search (`search.go`)

`SearchWords(text)` splits a search text on whitespace into words, and their patterns escaped for regular expressions, for the SQL functions of member searches (migration `add_members_search`): `search_fold` (lowercase, unaccented), `search_words_match(fields, words)` (every word inside at least one field) and `search_words_start(fields, patterns)` (a word starts a field, or a word within it).

## Single-instance jobs (`exclusive.go`)

`RunExclusive(ctx, handler, name, fn)` runs `fn` on at most one server instance at a time. It begins a write transaction, takes the transaction-level advisory lock derived from `name` (`pg_try_advisory_xact_lock(hashtextextended(name, 0))`) and:

| Situation                       | Result                                                   |
|---------------------------------|----------------------------------------------------------|
| Another instance holds the lock | `fn` is skipped; returns `false, nil`                    |
| `fn` succeeds                   | the transaction commits; returns `true, nil`             |
| `fn` fails                      | the transaction rolls back; returns `true` and the error |

The lock is released with the transaction. It prevents concurrent runs, not repeated ones, so guarded jobs (partition upkeep, sweeps) must stay idempotent.

## pgtype conversion helpers (`pgtypes.go`)

Type-safe converters between Go values and `pgtype` structs. Use these instead of instantiating `pgtype.XXX{...}` structs directly. Zero values (`pgtype.Text{}`, `pgtype.Bool{}`, etc.) are fine as-is — they represent NULL.

### Available functions

Each type provides up to three functions:

| Pattern              | Direction   | Description                                |
|----------------------|-------------|--------------------------------------------|
| `FromXXX(value)`     | Go → pgtype | Always returns a valid pgtype value        |
| `FromXXXPTR(*value)` | Go → pgtype | Returns null pgtype when pointer is nil    |
| `ToXXXPTR(pgtype)`   | pgtype → Go | Returns nil pointer when pgtype is invalid |

### Covered types

| Go type             | pgtype               | From             | FromPTR         | ToPTR          |
|---------------------|----------------------|------------------|-----------------|----------------|
| `string`            | `pgtype.Text`        | `FromString`     | `FromStringPTR` | `ToStringPTR`  |
| `bool`              | `pgtype.Bool`        | `FromBool`       | `FromBoolPTR`   | `ToBoolPTR`    |
| `time.Time` (date)  | `pgtype.Date`        | `FromDate`       | `FromDatePTR`   | `ToDatePTR`    |
| `float32`           | `pgtype.Float4`      | `FromFloat4`     | `FromFloat4PTR` | `ToFloat4PTR`  |
| `float64`           | `pgtype.Float8`      | `FromFloat8`     | `FromFloat8PTR` | `ToFloat8PTR`  |
| `int16`             | `pgtype.Int2`        | `FromInt2`       | `FromInt2PTR`   | `ToInt2PTR`    |
| `int32`             | `pgtype.Int4`        | `FromInt4`       | `FromInt4PTR`   | `ToInt4PTR`    |
| `int64`             | `pgtype.Int8`        | `FromInt8`       | `FromInt8PTR`   | `ToInt8PTR`    |
| `time.Time`         | `pgtype.Timestamptz` | `FromTime`       | `FromTimePTR`   | `ToTimePTR`    |
| `map[string]string` | `pgtype.Hstore`      | `FromDictionary` | —               | `ToDictionary` |

### Special

- **`NullString(s)`** — returns a null `pgtype.Text` when `s` is empty, valid otherwise. Use when an empty string should map to SQL NULL.
- **`FromInt4PTR`** — generic over `int8 | int16 | int32` for convenience.
- **`FromTimePTR` / `ToTimePTR`** — treat zero `time.Time` as null.
- **`FromDatePTR` / `ToDatePTR`** — treat zero `time.Time` as null.

## Health check

`CheckHealth`, registered as the `db` check of the [readiness](../health/README.md), pings the read and the write pools (`SELECT 1`, within `health.db.ping_timeout`, 1 s by default) and reads their usage. The durations are [health settings](../health/healthsettings/README.md), `health.db.slow_ping` by default 500 ms, and `health.db.busy_pool` by default 80 %:

| Status   | When                                                                                                               |
|----------|--------------------------------------------------------------------------------------------------------------------|
| `green`  | Both answer                                                                                                        |
| `yellow` | One answers in `slow_ping` or more, has `busy_pool` or more of its connections in use, or times out with none free |
| `red`    | One does not answer                                                                                                |

## fx integration

```go
fx.New(
    db.Module,
    // ...
)
```

The module provides a `Handler` interface. Connections are established on `fx.Lifecycle` start and closed on stop. A no-op driver is used before start and after stop to prevent panics.
