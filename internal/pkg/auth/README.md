# auth

Authentication and session management backed by JWT, Argon2id password hashing, and PostgreSQL.

## Overview

The `auth` package provides:

- Email/password authentication (Classic auth); the other sign-in methods (LDAP, OAuth, OIDC, SAML) live in [`signin`](../signin/README.md) and open their sessions here too
- JWT-based session tokens (HS256)
- One-Time Tokens (OTT) for email verification and password reset
- Session lifecycle management with configurable TTL
- The device of each session (client kind and version, User-Agent, IP) and its location from [`geoip`](../geoip/README.md)
- Ending sessions with a stored reason, and the list of a user's active sessions across workspaces
- Password hashing using Argon2id
- Automatic cleanup of expired sessions

## Authentication flow

![Authentication flow diagram](auth-flow.png)

<details>
<summary>Text version</summary>

```
Sign-in (any method, with User-Agent + X-BusyPeople-Client + X-BusyPeople-Device):
  email + password ──► Classic() ──────────────────────────────┐
  LDAP connection ──► signin.LDAPSignIn() ─────────────────────┼──► second factor (POST /sessions/mfa), trusted browser or none
  provider code (OAuth, OIDC, SAML) ──► signin.TradeSignIn() ──┘                              │
  account activation (PATCH /users/activate) ─────────────────────────────────────────────────┤
                                                                                              ▼
                                                                                    CreateSession(Device) ──► CreateToken() ──► JWT
                                                                                              │
                                                                                              ▼
                                                                              ParseClient() + GeoIP Lookup(IP) ──► SessionStarted ──► sessions.changed

Authenticated request:
  Authorization: Bearer <token>
       │
       ▼
  ParseToken() ──► validate JWT ──► lookup session in cache ──► check active ──► populate context
                                                                      │
                                                                      ▼
                                                 ended: 401 SessionEnded + data.end_reason

Ending sessions (sign-out, sessions list, password change or reset):
  DeleteSession / EndUserSession / EndOtherSessions ──► store end_reason ──► SessionsEnded
       ──► drop cache + close sockets (4401 <reason>)

One-Time Token (email verification, password reset):
  GetOneTimeToken() ──► send via email ──► ParseOneTimeToken(setUsed: true)
```

</details>

## Handler interface

| Method                 | Description                                                                                                                                                                                                                                                                                          |
|------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Classic`              | Authenticates by email and password                                                                                                                                                                                                                                                                  |
| `CheckPassword`        | Tells whether a password matches the user's                                                                                                                                                                                                                                                          |
| `CreateSession`        | Creates a new session (short or long TTL) from `CreateSessionParams`: user, workspace, sign-in method, whether it passed a second factor, and its restriction (`RestrictedMFAEnrollment`), and its `Device`: it stores the client, User-Agent, IP and GeoIP location, and publishes `SessionStarted` |
| `MFAPassed`            | Records that a session passed a second factor: lifts its restriction and makes it a recent sign-in                                                                                                                                                                                                   |
| `Reauthenticated`      | Records that the user of a session proved who they are again: a recent sign-in                                                                                                                                                                                                                       |
| `RenameSession`        | Names an active session, or clears its name, and publishes `SessionRenamed`                                                                                                                                                                                                                          |
| `RefreshSession`       | Extends session expiration and returns a new token                                                                                                                                                                                                                                                   |
| `DeleteSession`        | Signs a session out: ends it with the `signed_out` reason                                                                                                                                                                                                                                            |
| `EndUserSession`       | Ends one of a user's sessions with a reason (`ErrSessionNotFound` when it is not theirs or already ended)                                                                                                                                                                                            |
| `EndOtherSessions`     | Ends all of a user's active sessions but the kept one, with a reason, and returns their IDs                                                                                                                                                                                                          |
| `ListUserSessions`     | Lists a page of a user's active sessions in every workspace, the current one first, then the most recently used, with their count                                                                                                                                                                    |
| `EndWorkspaceSessions` | Ends a user's active sessions in one workspace but the kept one, with a reason, and returns their IDs                                                                                                                                                                                                |
| `ForgetSessions`       | Drops sessions from the cache, after the transaction that ended them committed                                                                                                                                                                                                                       |
| `GetSessionDuration`   | Returns the configured TTL for short or long sessions                                                                                                                                                                                                                                                |
| `CreateToken`          | Generates a JWT for a session                                                                                                                                                                                                                                                                        |
| `ParseToken`           | Validates a JWT and returns the associated session                                                                                                                                                                                                                                                   |
| `GetOneTimeToken`      | Creates a one-time token for a user with a given duration                                                                                                                                                                                                                                            |
| `GetValidOneTimeToken` | Returns the user's unused, unexpired token for a usage (it is derived from its row), or creates one: resent links keep the earlier ones working                                                                                                                                                      |
| `ParseOneTimeToken`    | Validates a one-time token and optionally marks it as used                                                                                                                                                                                                                                           |

Ending a session sets its expiration to now and stores its `EndReason`: `signed_out`, `ended_elsewhere`, `password_changed`, `password_reset`, `ended_by_admin` (an instance admin, or an admin of its workspace, signed it out) or `account_deactivated` (`expired` is only a metric label). It publishes `SessionsEnded` on the normal channel: the realtime hub closes the sessions' sockets with 4401 and the reason as close text. Inside a transaction, the cache entries are kept until the caller runs `ForgetSessions` after the commit. `ParseToken` refuses an ended session with a `SessionEndedError` carrying its reason, which REST answers as 401 `SessionEnded` with `data.end_reason`.

`ParseClient(header, userAgent)` reads the `X-BusyPeople-Client` header (`<kind>/<version>`, the version matching `[A-Za-z0-9._+-]{1,32}`): its kind is one of `web`, `desktop`, `android`, `iphone`, `ipad`, `cli` or `unknown`. Without the header, a User-Agent starting with `Mozilla/` is `web`. `ClientKind.Native` tells the kinds that do not run in a browser (`cli`, `desktop`, `android`, `iphone`, `ipad`), the one list of them: their realtime tickets skip the socket's Origin check ([realtime resource](../rest/resources/realtime/README.md#native-apps)). `NewDevice` builds a `Device` from these, the `X-BusyPeople-Device` header (`DeviceHeader`) and the client IP, with the User-Agent truncated to 256 bytes. That header is the name of the device an app runs on, as its user set it ("Julien's MacBook Pro"): `ParseDeviceName` percent-decodes it when it decodes, then `CleanDeviceName` drops invalid UTF-8 and control characters, trims it and cuts it at `MaxDeviceName` (64) characters, never inside one; empty is none. It is kept as the session's `device_name`, a label never trusted for anything, and `RefreshSession` replaces it when given one, since the user may rename their device. The apps send the header on every request: besides naming the session at sign-in, it lets the instance refuse an app older than its minimum version of it ([appversions](../appversions/README.md)); it never grants anything.

`RecentlyAuthenticated(sess, now)` tells whether a session's `authenticated_at` is within `RecentAuthWindow` (five minutes): changes to the second factors need it.

## Dependencies

| Interface  | Provider                                  |
|------------|-------------------------------------------|
| `Broker`   | [`broker`](../broker/README.md)           |
| `GeoIP`    | [`geoip`](../geoip/README.md)             |
| `Settings` | [`settings`](../settings/README.md)       |
| `Users`    | [`users`](../users/README.md)             |

## Permission model

**Every route input struct must embed exactly one auth type (no more, no less).** This is enforced by the `inputs` code generator, which refuses to generate code if the auth embed is missing or if multiple are present. Use `auth.MaybeAuthenticatedUser` for routes that should be accessible without authentication.

The `Check()` method runs before the handler and returns an error if the requirement is not met.

### Auth types (exactly one required per route)

| Embed                                                                              | Requirement                                   |
|------------------------------------------------------------------------------------|-----------------------------------------------|
| `auth.MaybeAuthenticatedUser`                                                      | Populates user from context, allows anonymous |
| `auth.AuthenticatedUser`                                                           | Requires a valid session (403 otherwise)      |
| `auth.AuthenticatedInstanceAdmin`                                                  | Requires `User.InstanceAdmin` (403 otherwise) |
| [`workspace.AuthenticatedWorkspaceUser`](../rest/middlewares/workspace/README.md)  | Requires workspace membership (403 otherwise) |
| [`workspace.AuthenticatedWorkspaceAdmin`](../rest/middlewares/workspace/README.md) | Requires workspace admin role (403 otherwise) |

Example usage in a route input:

```go
type InputGet struct {
    auth.AuthenticatedInstanceAdmin
    route.PaginationInput

    Key string `query:"name"`
}
```

## Settings

| Key                                 | Type     | Default | Description                                    |
|-------------------------------------|----------|---------|------------------------------------------------|
| `auth.long_ttl`                     | duration | 31 days | Long session TTL ("remember me")               |
| `auth.short_ttl`                    | duration | 1 hour  | Short session TTL                              |
| `auth.jwt_signing_key`              | string   | auto    | JWT signing secret (sensitive, min 32ch)       |
| `auth.one_time_token_secret`        | string   | auto    | OTT HMAC secret (sensitive)                    |
| `auth.password.min_length`          | uint8    | 0       | Minimum password length (0 = disabled), public |
| `auth.password.min_entropy_bits`    | uint16   | 50      | Minimum entropy bits (0 = disabled)            |
| `auth.password.strong_entropy_bits` | uint16   | 75      | Strong password threshold                      |
| `auth.password.allow_common`        | bool     | false   | Allow common passwords                         |

JWT and OTT secrets are auto-generated on first startup if not already set.

### Common password check

When `auth.password.allow_common` is `false` (the default), passwords are checked against an embedded list of the 10,000 most common passwords from the [SecLists](https://github.com/danielmiessler/SecLists) project (`xato-net-10-million-passwords-10000.txt`). The list is loaded at startup via `go:embed` from `thirdparty/commonpasswords/list.txt` and stored in a case-insensitive lookup map (see `thirdparty.IsCommonPassword`).

## fx integration

```go
fx.New(
    auth.Module,
    // ...
)
```

The module registers lifecycle hooks to initialize secrets and start the expired session cleanup ticker (runs every 30 seconds, processes batches of 1000).

## Metrics

The [metrics](../metrics/README.md) of sign-ins, sessions and tokens, declared in [metrics.go](metrics.go) (`bp_auth_<category>_...`).

| Metric                     | Type      | Labels   | Description                                                                                                                                                           |
|----------------------------|-----------|----------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `logins_total`             | counter   | `result` | Sign-in attempts by email and password: `success`, `bad_credentials` (unknown email or wrong password), `inactive` (not validated yet) or `error`                     |
| `sessions_created_total`   | counter   |          | Sessions created                                                                                                                                                      |
| `sessions_refreshed_total` | counter   |          | Sessions refreshed                                                                                                                                                    |
| `sessions_ended_total`     | counter   | `reason` | Sessions ended: `signed_out`, `ended_elsewhere`, `password_changed`, `password_reset`, `ended_by_admin`, `account_deactivated`, or `expired` (deleted by the cleaner) |
| `sessions_active`          | gaugefunc |          | Sessions not expired, read from the database once a second at most; the same on every instance, read it with `max()`                                                  |
| `tokens_refused_total`     | counter   | `reason` | Tokens refused: `malformed`, `expired`, `ended_session` or `unknown_session`                                                                                          |
