# users

User management.

## Overview

The `users` package provides the `Handler` interface for retrieving users and the `User` interface representing a single user instance. A `User` carries its database and cache handles, enabling direct operations such as updating names or changing passwords without going back through `Handler`.

## Handler

`Handler` is the top-level interface implemented by `Instance`:

| Method       | Description                                                                                                                                                                                                                           |
|--------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Create`     | Create a new user, publish `UserCreated` and write an admin log entry; with `Bot`, an [integration's bot](../integrations/README.md#bots) (kind `bot`, no password, never instance admin)                                             |
| `Get`        | Retrieve a user by ID (cached, 10 min TTL)                                                                                                                                                                                            |
| `GetByEmail` | Retrieve a user by email (cached, 10 min TTL)                                                                                                                                                                                         |
| `List`       | Paginated list with optional email, last name, and workspace (its current members) filters; people only, or bots only with `Bots`                                                                                                     |
| `Update`     | Partial update of user fields, publish `UserUpdated` (with the user's time zone and locale after the change) and write an admin log entry; `TimeZone` (a `types.Patch`) sets or clears the time zone, checked against the tz database |

Both methods accept an optional `pgx.Tx` for transactional reads. Results are cached via `cachestore.Once`; cache keys are `user:<id>` and `user-email:<sha256(email)>`.

### Cache invalidation

Only `UserInstance.Update` and `UserInstance.SetPassword` write the `users` table (the `UpdateUser` query; activation, `instance_admin`, password, locale and time zone all go through it). Both forget the user's two cache entries (`ForgetCache`) once written: otherwise a sign-in would read the cached user, with its old password hash, for up to 10 minutes. With their own transaction, that is after its commit. With a caller's transaction, they forget right away, and the caller calls `ForgetCache` again once it committed: a read between the write and the commit would put the old user back in the cache. `Handler.Update` does it for the transaction it opens; [`PATCH /users/recover`](../rest/resources/users/README.md#patch-recover--reset-password-with-token) and the activation of an invited account by a [sign-in](../signin/README.md) for theirs.

## User

`User` represents a single user and is returned by `Get`, `GetByEmail`, and `UserFromDB`:

| Method          | Description                                                                                                      |
|-----------------|------------------------------------------------------------------------------------------------------------------|
| `Active`        | Whether the user account is active                                                                               |
| `Bot`           | Whether the user is an integration's bot (kind `bot`)                                                            |
| `CreatedAt`     | When the user was created                                                                                        |
| `Email`         | Email address                                                                                                    |
| `ForgetCache`   | Drop the user's cache entries (`user:<id>`, `user-email:<sha256(email)>`)                                        |
| `GetNames`      | Get names (title, first, middle, last, nickname)                                                                 |
| `HasPassword`   | Whether the user has a password set                                                                              |
| `ID`            | User identifier (`types.IDV7`)                                                                                   |
| `InstanceAdmin` | Whether the user is an instance administrator                                                                    |
| `Locale`        | User's locale (falls back to `i18n.DefaultLocale`)                                                               |
| `Password`      | Hashed password string (empty if unset)                                                                          |
| `SetNames`      | Update names for a workspace (partial update semantics)                                                          |
| `SetPassword`   | Validate, hash and persist a new password (`ErrBot` for a bot), update the instance and forget the cache entries |
| `TimeZone`      | IANA time zone, nil when unset (the device's is used)                                                            |
| `UpdatedAt`     | When the user was last updated                                                                                   |

## Names

Names are scoped per workspace (`types.NullIDV7`). A null workspace represents the user's global/default names.

### `GetNames(ctx, workspace, tx...)`

Returns the current names for the given workspace. Results are cached (10 min TTL) with key `user:user_names:<id>:<workspace|instance>`.

**Fallback semantics:** when no workspace-specific row exists, `GetNames` falls back to the instance-level names (`workspace IS NULL`). Calling with a NULL workspace returns the instance-level names directly with no fallback.

| Argument         | Returned                                                   |
|------------------|------------------------------------------------------------|
| `workspace=NULL` | instance-level row, or empty `Names{}` if none             |
| `workspace=X`    | row for `X` if it exists, otherwise the instance-level row |

> **Cache caveat:** the result is cached under the workspace key passed in. A fallback hit for `workspace=X` therefore caches the instance-level names under the `X` key, and `SetNames(NULL, ...)` only invalidates the `NULL` key. Workspace-keyed entries that were populated via fallback can stay stale until the 10-minute TTL expires.

### `Names.DisplayName(fallback, nicknames)`

How the server names a member in what it writes (mails, digests, calendar feeds): their nickname when `nicknames` (the workspace's `workspace.nicknames` setting, read by the caller), else their first and last names, else `fallback` (their email).

### `SetNames(ctx, workspace, names, tx...)`

Partial-update semantics:

| Field value | Behavior          |
|-------------|-------------------|
| `nil`       | No change         |
| `""`        | Remove (set NULL) |
| `"value"`   | Set to value      |

When no fields are changed (all `nil`), `SetNames` delegates to `GetNames` and returns the current state. On successful upsert, the names cache entry for the targeted workspace is invalidated. Inputs are validated against max-length constraints (title: 8, first/middle/last: 128, nickname: 64).

## AuthHandler

`AuthHandler` is a narrow interface for password operations, defined here to avoid a circular import with the [`auth`](../auth/README.md) package:

| Method             | Description                       |
|--------------------|-----------------------------------|
| `CryptPassword`    | Hash a plaintext password         |
| `ValidatePassword` | Validate password strength/policy |

## Errors

| Error                   | Description                                                                                |
|-------------------------|--------------------------------------------------------------------------------------------|
| `ErrEmailAlreadyExists` | Email is already taken                                                                     |
| `ErrNoSuchUser`         | User does not exist                                                                        |
| `ErrBot`                | A password, instance admin rights or deactivation for a bot, which its integration manages |
| `ErrInvalidTimeZone`    | `Update` with a time zone the tz database does not know                                    |
| `ErrInvalidLocale`      | `Update` with a locale the server does not support                                         |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_users_accounts_...`). The recovery steps are counted by the REST resource, which handles them.

| Metric                      | Type      | Labels | Description                                                                                                                                                                         |
|-----------------------------|-----------|--------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `accounts_created_total`    | counter   |        | User accounts created; counted before the commit of a transaction the caller gives, so a rollback still counts                                                                      |
| `accounts_recoveries_total` | counter   | `step` | Account recoveries: `requested` (the recovery mail is queued), `ignored` (unknown email or not allowed to recover: no mail, the same answer) or `completed` (a new password is set) |
| `accounts_active`           | gaugefunc |        | Active user accounts, read from the database once a second at most; the same on every instance, read it with `max()`                                                                |

## Dependencies

| Dependency                                     | Description                        |
|------------------------------------------------|------------------------------------|
| [`adminlogs.Handler`](../adminlogs/README.md)  | Audit log on `Create`              |
| [`broker.Handler`](../broker/README.md)        | `UserCreated` outbox publish       |
| [`cachestore.Storer`](../cachestore/README.md) | Redis cache layer                  |
| [`db.Handler`](../db/README.md)                | Database access (read/write split) |
| `*zap.Logger`                                  | Structured logger                  |
