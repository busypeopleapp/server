# resources/sessions

Session management endpoints for authentication, token refresh, and logout.

## Overview

The `sessions` resource handles user session lifecycle: creating sessions via email/password login or a sign-in at a provider, retrieving current session information, refreshing tokens, checking session validity, and deleting sessions (logout).

## Endpoints

| Method | Path                       | Auth                                                         | Status | Description                                                                                               |
|--------|----------------------------|--------------------------------------------------------------|--------|-----------------------------------------------------------------------------------------------------------|
| POST   | `/sessions`                | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `201`  | Create a session (email/password, or a provider's one-time code), or `200` with a second factor to answer |
| POST   | `/sessions/app`            | [`AuthenticatedUser`](../../middlewares/auth/README.md)      | `201`  | Hand the browser's sign-in, or its confirmation, to an app: a one-time code bound to its PKCE challenge   |
| POST   | `/sessions/mfa`            | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `201`  | Answer a sign-in's second factor and create its session                                                   |
| POST   | `/sessions/reauth/options` | [`AuthenticatedUser`](../../middlewares/auth/README.md)      | `200`  | Ask for a security key, to confirm it is the user                                                         |
| POST   | `/sessions/reauth`         | [`AuthenticatedUser`](../../middlewares/auth/README.md)      | `200`  | Confirm it is the user: the session counts as a recent sign-in                                            |
| GET    | `/sessions`                | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Get current session and user information                                                                  |
| HEAD   | `/sessions`                | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Check if session is valid                                                                                 |
| PATCH  | `/sessions`                | [`AuthenticatedUser`](../../middlewares/auth/README.md)      | `200`  | Name the current session, to tell it apart in the sessions list                                           |
| DELETE | `/sessions`                | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Delete the current session (logout)                                                                       |
| GET    | `/sessions/refresh`        | [`AuthenticatedUser`](../../middlewares/auth/README.md)      | `200`  | Refresh session and get a new token                                                                       |

Every route answers with `Cache-Control: private, no-store`, set for the whole resource ([`Server.NoStore`](../../README.md#caching)): the answers hold the session's token, at the same URL for everyone. Errors have `no-store`, like all those of the server.

## POST / — Create session

Authenticates a user with email and password, or with the one-time `code` of a sign-in at a provider, then creates a new session. Optionally accepts a workspace to associate with the session.

| Field          | Type     | Required       | Description                                                                                                       |
|----------------|----------|----------------|-------------------------------------------------------------------------------------------------------------------|
| `email`        | `string` | without `code` | User email address                                                                                                |
| `password`     | `string` | without `code` | User password                                                                                                     |
| `code`         | `string` | no             | One-time code of a [sign-in at a provider](../../../signin/README.md), from the web app's `/auth/callback`        |
| `connection`   | `uuid`   | no             | The workspace's LDAP identity provider to check `email` and `password` at ([LDAP](#sign-in-at-an-ldap-directory)) |
| `long`         | `bool`   | no             | Create a long-lived session                                                                                       |
| `device_token` | `string` | no             | Device token of a browser trusted in the workspace: it skips the second factor                                    |
| `code_verifier` | `string` | no            | With a `code` of [`POST /app`](#post-app--hand-the-sign-in-to-a-desktop-mobile-or-command-line-app): the app's PKCE verifier |

A workspace can be provided via the `X-Busypeople-Workspace` header: it becomes the session's `workspace`. Without it, the session is opened outside any workspace.

Each session records its device, shown in the sessions list (`GET /users/me/sessions`, see [users](../users/README.md)): the `X-BusyPeople-Client` header (`<kind>/<version>`, the kind one of `web`, `desktop`, `android`, `iphone`, `ipad`, `cli`, the version matching `[A-Za-z0-9._+-]{1,32}`), the `User-Agent` header (at most 1024 characters, stored cut to 256 bytes), the client IP and its location from [GeoIP](../../../geoip/README.md). Without `X-BusyPeople-Client`, a browser's User-Agent makes it `web`, anything else `unknown`. An app also names the device it runs on in `X-BusyPeople-Device`, as its user set it in their system ("Julien's MacBook Pro"), in UTF-8, percent-encoded when it is not ASCII (fetch only sends Latin-1 header values): it becomes the session's `device_name`, for the user to tell two sessions of the same app apart. It is a label, never trusted for anything, and never refuses a sign-in: it is percent-decoded when it decodes, its invalid UTF-8 and control characters dropped, trimmed and cut at 64 characters (never inside one); nothing left is none (`null`). A browser cannot send it. `POST /mfa` reads the same headers, and so does the app code trade below.

In a workspace whose [allowed email domains](../../../workspacesettings/README.md#sign-in-settings) leave out the user's email, the answer is `401 EmailDomainNotAllowed`. In a workspace that turned passwords off for its identity providers ([connections](../../../connections/README.md#password-sign-in)), a password sign-in is `401 SignInMethodRevoked` with `data.method: password`. Both are checked only once the email and password are valid: a wrong password is always `401 BadAuthentication`, so the answer never tells which emails have an account. An invited account not activated yet has no password to check: it is `401 BadAuthentication` too.

The session answered carries `method`, how the user signed in (`password`, the provider: `google`, `apple`, `microsoft`, `linkedin`, `github`, or `oidc:<connection id>`, `saml:<connection id>` or `ldap:<connection id>` for a workspace's identity provider), `method_name`, the provider's or the identity provider's name (`null` for a password), `authenticated_at`, when they did (a refresh keeps both), `mfa`, whether it passed a second factor, `name`, the name the user gave it (`null` when none, see [`PATCH /`](#patch---name-the-session)), `device_name`, the device's name as its app gave it (`X-BusyPeople-Device`, `null` when none; never the session's `name`, which stays the user's), and `restricted` (see below).

### Sign-in at a provider

The web app gets `code` at its `/auth/callback` (see [signin](../../../signin/README.md#flow)), valid two minutes and once, and sends it here, in the same workspace. The identity is linked to the account on its first sign-in, and an invited account is activated when the sign-in started with intent `activate`. An unknown, expired or used code is `401 BadAuthentication`. The second factor is then only proposed (`optional` challenge), unless the workspace requires one; a provider that checked one already (Apple, Microsoft with `mfa` in `amr`) opens the session with `mfa: true`.

### Sign-in at an LDAP directory

In a workspace, `email` and `password` are checked at its LDAP directory when one of its LDAP [identity providers](../../../connections/README.md#configuration-of-an-ldap-connection) that can sign in finds the email, on a domain the workspace verified; at the one named by `connection` when given, on any domain. Otherwise they are the account's email and password: the login page keeps one form ([signin](../../../signin/README.md#ldap-connections)). The identity is linked on its first sign-in, then the second factor is required, as after a password. A wrong password, an unknown email or an account that cannot sign in is `401 BadAuthentication`, as for a password; an invited account whose invitation is not accepted yet is `401 AccountNotActivated` (the directory proved the password); `connection` outside a workspace too. A `connection` turned off is `401 SignInMethodRevoked` with `data.method: ldap:<connection id>`. Too many attempts (10 per email, 50 per IP address, in 15 minutes) are `429 RateLimit`; a directory out of reach is `503 DirectoryUnavailable`.

### Second factor

Once the credentials (and the email domain) are valid, the [second factor policy](../../../mfa/README.md#sign-in) decides:

- A user with a second factor gets `200` with `mfa` instead of a session: `challenge`, `expires` (five minutes), `attempts_left`, `factors` (`totp`, `webauthn`, `recovery_code` while some are left), `optional`, `trust_days`, the workspace's, and `webauthn`: with a security key among the factors, the options to pass to `navigator.credentials.get` (`null` otherwise). They answer it at `POST /sessions/mfa`.
- Unless `device_token` is a browser still trusted in the workspace: the session opens (`201`, `mfa: true`) with a new `device` token, which replaces the old one.
- A user without one, in a workspace that [requires one](../../../mfa/README.md#settings), gets a session `restricted` to `mfa_enrollment`: it serves only the routes that add a second factor (and the session routes); every other route answers `403 MfaEnrollmentRequired`. Adding the factor lifts the restriction.

## POST /app — Hand the sign-in to a desktop, mobile or command line app

The desktop, mobile and command line apps sign in through the system browser: once the user is signed in there and clicks to open the app, the web app asks for a one-time code for it. The caller's session must not be restricted. In a workspace, the app's session is in that workspace. Outside any, on the admin host, it is outside any too, for instance admins only: anyone else gets `403 NotInstanceAdmin`.

| Field                   | Type     | Required | Description                                                                                         |
|-------------------------|----------|----------|-----------------------------------------------------------------------------------------------------|
| `code_challenge`        | `string` | yes      | The app's PKCE challenge: the unpadded base64url of the SHA-256 of its verifier (43 characters)     |
| `code_challenge_method` | `string` | yes      | `S256`                                                                                              |
| `redirect_uri`          | `string` | yes      | `busypeople://auth/callback`, the app's loopback server `http://127.0.0.1:<port>/callback` (or `[::1]`), or `urn:ietf:wg:oauth:2.0:oob` (out of band) |
| `state`                 | `string` | yes      | The app's state (at most 256 characters), given back with the code                                  |
| `intent`                | `string` | no       | `signin` (the default): a code for `POST /sessions`; `reauth`: a code for `POST /reauth`            |

The answer (`201`) has `code`, valid two minutes and once, `redirect`, `redirect_uri` with `code` and `state`, where the browser goes, and `expires`. Another redirect, or a challenge that is not 43 characters of base64url, is `422 InvalidRequest` ([signin](../../../signin/README.md#desktop-mobile-and-command-line-apps)).

Out of band (`urn:ietf:wg:oauth:2.0:oob`), for an app that cannot take the code itself (a command line app over SSH), there is no `redirect`: the browser shows `code`, 12 characters of Crockford's base32 (`0`-`9` and `A`-`Z` without `I`, `L`, `O`, `U`), which the user types in the app, and it lives ten minutes. The app's PKCE verifier, not the code, keeps it useless to anyone else.

The app then sends `code` and `code_verifier` to `POST /sessions`, with the same workspace's `X-Busypeople-Workspace` (none for a code given outside any) and its `X-BusyPeople-Client` (`desktop/<version>`, `iphone/<version>`, `cli/<version>`…), which names the session in the sessions list: the session opened is always long, with the browser session's `method`, `mfa` and `authenticated_at` (it counts as a recent sign-in no longer than the browser's session does), and no second factor is asked again. An out-of-band code is read whatever its case, spaces and dashes. An unknown, expired or used code, a wrong verifier (which uses the code up), another workspace, or a code outside any workspace for a user who is no longer an instance admin, is `401 BadAuthentication`, and so is a `reauth` code.

With `intent` `reauth`, the code confirms it is the user in the app instead, for a user whose only methods are ones the app cannot use (a security key, a passkey, a provider): the caller's session must have confirmed it within five minutes, or the answer is `403 RecentAuthRequired`; the web app then confirms in the browser ([`POST /reauth`](#post-reauth--confirm-it-is-the-user)) and asks again. The answer is the same. The app sends `code` and `code_verifier` to `POST /reauth` with its own session ([signin](../../../signin/README.md#confirming-it-is-the-user-in-an-app)).

## POST /mfa — Answer the second factor

| Field           | Type     | Required | Description                                                                                               |
|-----------------|----------|----------|-----------------------------------------------------------------------------------------------------------|
| `challenge`     | `string` | yes      | `mfa.challenge` of `POST /sessions`                                                                       |
| `factor`        | `string` | yes      | `totp`, `webauthn`, `recovery_code` (used up), or `skip` for an optional one                              |
| `code`          | `string` | no       | The code, for `totp` and `recovery_code`                                                                  |
| `assertion`     | `object` | no       | For `webauthn`, the `PublicKeyCredential` `navigator.credentials.get` gave for `mfa.webauthn`, `toJSON()` |
| `trust_browser` | `bool`   | no       | Trust the browser in the workspace: the answer carries its `device`                                       |

It answers `201` with the session, as `POST /` does, and with `trust_browser` in a workspace that trusts browsers, `device` (`token`, `expires`): send the token as `device_token` at the next sign-ins. A wrong code is `401 MfaInvalid` with `data.attempts_left`; after five, the challenge is over (`429 MfaTooManyAttempts`). An expired challenge is `401 MfaChallengeExpired`. Both mean signing in again. Skipping a challenge that is not optional is `400 InvalidRequest`. Rate limited to 30 requests a minute.

## POST /reauth — Confirm it is the user

Changes to the second factors need a recent sign-in, within five minutes (`403 RecentAuthRequired` otherwise). This route makes the session one, with the user's `password` (their directory password for a session opened with an LDAP identity provider; `429 RateLimit` after too many attempts, `503 DirectoryUnavailable` when the directory is out of reach), a `code` of their authenticator app, a sign-in at a provider linked to the account (`signin_code`, the one-time code of [`POST /auth/{provider}/link`](../signin/README.md) with intent `reauth`), or a security key: `POST /reauth/options` answers `ceremony`, `options` (for `navigator.credentials.get`) and `expires` (`422 MfaNotSetUp` without a key), then send `ceremony` and `assertion` here. It answers `200` with the session, as `GET /` does, without its token. A wrong password or an invalid `signin_code` is `401 BadAuthentication`, a wrong code or key, or an expired ceremony, `401 MfaInvalid`. Allowed in a restricted session.

In an app, `code` and `code_verifier` hand over a confirmation made in the browser: `code` is the one-time code of [`POST /app`](#post-app--hand-the-sign-in-to-a-desktop-mobile-or-command-line-app) with `intent` `reauth`, `code_verifier` the verifier of its challenge. The session's `authenticated_at` becomes the time the browser confirmed (never earlier than it was), so it counts as a recent sign-in for the rest of the browser's five minutes. A code of another user or workspace, a `signin` code, an unknown, expired or used code, or a wrong verifier, is `401 BadAuthentication`, and the code is used up.

### A session belongs to its workspace

A session works only in the workspace it was opened in. A request whose `X-Busypeople-Workspace` header names another workspace answers `401 SessionWrongWorkspace`, before any route runs ([workspace middleware](../../middlewares/workspace/README.md#sessions-are-bound-to-their-workspace)); so does a request sending any header with a session opened outside a workspace. Instance admins get no exception. Each workspace's address signs in on its own.

### Sessions outside any workspace

A session opened without the header (`session.workspace` `null`), for example on the instance's own address, works for any user, member of a workspace or not, on the routes that need no workspace: the session routes, `GET /users/{user_id}/workspaces` for oneself (where to go next), `PATCH /users/me`, `GET /exports` and `GET /exports/{export_id}/content`, `POST /realtime/tickets`, and the instance admin routes for instance admins. It never reaches a workspace's routes.

A member who erased their data from their only workspace, or whose workspace was deleted, still has their account: they sign in this way and download their exports until these expire.

## GET / — Session info

Returns session and user information from the current authentication context. Requires a valid token, session, and user — returns `401 Unauthorized` otherwise. The user includes `time_zone` (IANA, `null` when unset: the device's is used) and `locale` (the language of what the server writes for them), as does `POST /`.

## HEAD / — Check session

Lightweight check that returns `204` if the session is valid, `401` otherwise. No response body.

## PATCH / — Name the session

Names the caller's current session, to tell it apart in their [sessions list](../users/README.md#get-mesessions--my-sessions) ("Work laptop"), and answers like [`GET /`](#get---session-info). An empty or `null` `name` clears it. The user's sockets get a `sessions.changed` [realtime](../../../realtime/README.md#session-changes) frame. `401 BadAuthentication` for a session that ended meanwhile.

| Field  | Source | Type     | Required | Description                                                                    |
|--------|--------|----------|----------|--------------------------------------------------------------------------------|
| `name` | body   | `string` | no       | Name of the session, trimmed, 64 characters at most; empty or `null` clears it |

## DELETE / — Logout

Signs the current session out: it ends with the `signed_out` reason, and its token then answers `401 SessionEnded`. Returns `204` regardless of whether a session was present.

## GET /refresh — Refresh session

Extends the session expiration and returns a new JWT token. Requires authentication. A session opened with a workspace's identity provider is [checked there again](../../../signin/README.md#sessions-of-the-identity-providers) first: one the identity provider (its refresh token is refused) or the workspace (the connection cannot sign in any more) no longer lets in is ended, `401 SignInMethodRevoked` with its `data.method`.

An app's `X-BusyPeople-Device` header, read as at sign-in, renames the session's `device_name` when it differs, since the user may rename their device; a refresh without it (or with nothing left once cleaned) leaves the name as it is.

## Dependencies

| Dependency                                                  | Description                                                                                       |
|-------------------------------------------------------------|---------------------------------------------------------------------------------------------------|
| [`auth.Handler`](../../../auth/README.md)                   | Authentication and session logic                                                                  |
| [`MFA`](../../../mfa/README.md)                             | Second factor policy, challenges and trusted browsers                                             |
| [`Users`](../../../users/README.md)                         | The user of a sign-in that passed its second factor                                               |
| [`SignIn`](../../../signin/README.md)                       | Trades the one-time codes of the sign-ins at providers; the password and identity provider checks |
| [`WorkspaceSettings`](../../../workspacesettings/README.md) | Whether a workspace allows an email address                                                       |
| [`db.Handler`](../../../db/README.md)                       | Database access                                                                                   |
| `*zap.Logger`                                               | Structured logging                                                                                |
| [`rest.Server`](../../README.md)                            | HTTP server for route registration                                                                |

## fx integration

```go
fx.New(
    sessions.Module,
    // ...
)
```
