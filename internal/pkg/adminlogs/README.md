# adminlogs

Append-only audit log for admin operations, with built-in retention.

## Overview

The `adminlogs` package records actions performed by instance administrators (creating/updating/deleting settings, users, workspaces, etc.) and exposes a paginated list for admin browsing. Entries are persisted in the `admin_logs` table.

An env-driven retention (`ADMINLOGS_RETENTION_DAYS`) controls how long entries are kept. The package starts a background goroutine on fx start that runs hourly and deletes entries older than the configured retention; it stops cleanly on fx shutdown.

## Handler Interface

| Method   | Description                                                        |
|----------|--------------------------------------------------------------------|
| `Create` | Records a new admin log entry                                      |
| `List`   | Paginated browse with filters (admin, action, subject, time range) |

The retention cleanup is internal — driven by the lifecycle hook, not exposed on `Handler`. Tests can drive a single retention pass via `(*Instance).CleanupOnce()`.

## Configuration

| Env var                    | Type     | Default | Validation       | Description                                    |
|----------------------------|----------|---------|------------------|------------------------------------------------|
| `ADMINLOGS_RETENTION_DAYS` | `uint16` | `90`    | `min=1,max=3650` | Days to keep admin log entries before deletion |

## Schema

| Column         | Type                     | Notes                                                                                                                                                                             |
|----------------|--------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `id`           | `UUID`                   | v7, auto-generated                                                                                                                                                                |
| `admin`        | `UUID NULL → users(id)`  | Acting admin; NULL = system-initiated event                                                                                                                                       |
| `created_at`   | `TIMESTAMPTZ`            | Auto `NOW()`                                                                                                                                                                      |
| `action`       | `admin_log_action`       | ENUM: `create`, `read`, `update`, `delete`                                                                                                                                        |
| `subject_type` | `admin_log_subject_type` | ENUM: `setting`, `user`, `workspace`, `workspace_admin`, `chat`, `workspace_members`, `project`, `workspace_group`, `integration`, `workspace_domain`, `workspace_sso_connection`, `project_group`, `call_node`, `call_key` |
| `subject_id`   | `TEXT`                   | UUID for users/workspaces/chats/domains...; key for settings                                                                                                                      |
| `metadata`     | `JSONB`                  | Flat string-to-string map                                                                                                                                                         |
| `request_id`   | `UUID NULL`              | Originating HTTP request ID                                                                                                                                                       |
| `ip_address`   | `INET NULL`              | Originating IP                                                                                                                                                                    |

## Usage

```go
_, err := h.Create(ctx, adminlogs.CreateParams{
    Admin:       &adminID,
    Action:      repository.AdminLogActionUpdate,
    SubjectType: repository.AdminLogSubjectTypeSetting,
    SubjectID:   "smtp_host",
    Metadata:    map[string]string{"old": "smtp.old", "new": "smtp.new"},
    RequestID:   &reqID,
    IPAddress:   &ip,
})
```

`Metadata` is a flat `map[string]string`. Nested or non-string payloads are intentionally not supported. `nil`/empty stores `{}`.

### Context fallbacks

When `RequestID` or `IPAddress` are left `nil`, `Create` falls back to values stored on the request context by the corresponding HTTP middlewares:

| Param       | Fallback source                                                                                          |
|-------------|----------------------------------------------------------------------------------------------------------|
| `RequestID` | [`requestid.Get(ctx)`](../rest/middlewares/requestid/README.md) — the originating request ID, if present |
| `IPAddress` | [`remoteaddr.Get(ctx)`](../rest/middlewares/remoteaddr/README.md) — the client IP, if non-zero           |

Explicit values always take precedence over the context fallback. When neither is available, the field is recorded as `NULL`.

`Admin` has no context fallback — callers must pass it explicitly. The package intentionally does not import `authctx` so it can be used from packages (such as `users`) that `authctx` already depends on.

## Lifecycle

`Module` registers `OnStart`/`OnStop` hooks that:

- **OnStart**: launch a goroutine that ticks every hour and deletes entries older than `now - ADMINLOGS_RETENTION_DAYS * 24h`. Errors are logged and swallowed; the loop keeps running.
- **OnStop**: cancel the running context and stop the ticker. The goroutine exits on the next tick or when the cancelled context is observed.

## Dependencies

| Dependency                                               | Description                      |
|----------------------------------------------------------|----------------------------------|
| [`db.Handler`](../db/README.md)                          | Database access                  |
| `fx.Lifecycle`                                           | Start/stop hooks                 |
| `*zap.Logger`                                            | Structured logging               |
| [`requestid`](../rest/middlewares/requestid/README.md)   | Request ID fallback from context |
| [`remoteaddr`](../rest/middlewares/remoteaddr/README.md) | Client IP fallback from context  |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_adminlogs_entries_...`).

| Metric          | Type    | Labels                   | Description                                                                                   |
|-----------------|---------|--------------------------|-----------------------------------------------------------------------------------------------|
| `total`         | counter | `action`, `subject_type` | Entries recorded; counted when written, so an entry whose transaction rolls back still counts |
| `cleaned_total` | counter |                          | Entries deleted by the retention cleanup                                                      |

## fx integration

```go
fx.New(
    adminlogs.Module,
    // ...
)
```
