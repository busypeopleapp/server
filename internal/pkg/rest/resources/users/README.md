# resources/users

REST endpoints for user management and password recovery.

## Overview

The `users` resource exposes endpoints for creating users within a workspace and handling password recovery flows.

## Endpoints

| Method | Path                                 | Auth                                                                  | Status | Description                                                                                                                                                                                                                                                                                                  |
|--------|--------------------------------------|-----------------------------------------------------------------------|--------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| GET    | `/users`                             | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | List/search users; `workspace` keeps its current members only                                                                                                                                                                                                                                                |
| GET    | `/users/{user_id}`                   | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | Get user by ID                                                                                                                                                                                                                                                                                               |
| GET    | `/users/{user_id}/workspaces`        | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `200`  | Get user workspaces: one's own, or anyone's for instance admins                                                                                                                                                                                                                                              |
| PATCH  | `/users/me`                          | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `200`  | Update my preferences (time zone)                                                                                                                                                                                                                                                                            |
| GET    | `/users/me/onboarding`               | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | My "Get set up" checklist in the session workspace: `state` (`active`, `completed`, `dismissed`) and its `steps`, done from what I did (see [onboarding](../../../onboarding/README.md))                                                                                                                     |
| GET    | `/users/me/sessions`                 | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `200`  | My active sessions in every workspace, by page with the current one first, with their device and location ([sessions](#get-mesessions--my-sessions))                                                                                                                                                         |
| DELETE | `/users/me/sessions/{session_id}`    | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `204`  | Sign one of my sessions out; `404` for a session not mine or already ended                                                                                                                                                                                                                                   |
| DELETE | `/users/me/sessions`                 | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `200`  | Sign out all my other sessions, in every workspace: `{ended}`; needs a recent sign-in                                                                                                                                                                                                                        |
| PATCH  | `/users/me/password`                 | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `204`  | Change my password, or set a first one (recent sign-in), optionally signing out my other sessions                                                                                                                                                                                                            |
| PATCH  | `/users/me/onboarding`               | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Skip or bring back a step (`skip`, `unskip`), report `calls` or `palette` done (`done`: calls or palette), dismiss the checklist (`dismiss`: true or false) or start it over (`reset`: true), one change a call; `422` for an unknown step, `done` with another step, `reset`: false or more than one change |
| PATCH  | `/users/{user_id}`                   | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | Update a user                                                                                                                                                                                                                                                                                                |
| PATCH  | `/users/{user_id}/names`             | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | Update a user's names in the instance                                                                                                                                                                                                                                                                        |
| PATCH  | `/users/{user_id}/names/{workspace}` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | Update a user's names in a workspace                                                                                                                                                                                                                                                                         |
| DELETE | `/users/{user_id}/sessions`          | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | Sign a user out of every session, in every workspace: `{ended}` ([sessions](#delete-user_idsessions--sign-a-user-out))                                                                                                                                                                                       |
| POST   | `/users`                             | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `201`  | Create a user in one or more workspaces, and invite them ([creation](#post---create-user))                                                                                                                                                                                                                   |
| POST   | `/users/recover`                     | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)          | `204`  | Request password recovery                                                                                                                                                                                                                                                                                    |
| PATCH  | `/users/recover`                     | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)          | `204`  | Reset password with token                                                                                                                                                                                                                                                                                    |
| PATCH  | `/users/activate`                    | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)          | `200`  | Choose the password of an invited account, and sign in                                                                                                                                                                                                                                                       |

## GET / — List users

Returns a paginated list of users with optional filters.

| Field       | Source | Type     | Required | Description                                                                            |
|-------------|--------|----------|----------|----------------------------------------------------------------------------------------|
| `email`     | query  | `string` | no       | Partial match on user email                                                            |
| `workspace` | query  | `IDV7`   | no       | Filter by workspace membership                                                         |
| `bots`      | query  | `bool`   | no       | Lists the [integrations' bots](../../../integrations/README.md#bots) instead of people |

Each user has a `kind`: `person`, or `bot` (an integration's bot, managed by its integration).

Supports pagination via the `Range` header.

## GET /{id} — Get user by ID

Retrieves a user by its unique identifier. When `details=true`, also returns the user's workspaces (`workspaces`: slugs by workspace id) and names (`names`: by workspace id, the empty key for those in the instance).

| Field     | Source | Type   | Required | Description                  |
|-----------|--------|--------|----------|------------------------------|
| `id`      | path   | `IDV7` | yes      | Identifier of the user       |
| `details` | query  | `bool` | no       | Include workspaces and names |

Returns `UserOutput` by default, or `UserDetailsOutput` when `details=true`, which adds `mfa_enabled`: whether the user has a second factor (an instance admin resets them at [`DELETE /users/{user_id}/mfa`](../mfa/README.md#reset)).

Returns `404 Not Found` if the user does not exist.

## GET /{user_id}/workspaces — Get user workspaces

Returns the workspaces the user is an active member of, deleted ones left out, oldest membership first. A user reads their own (`403` for anyone else's), with any session, also one opened outside any workspace ([sessions](../sessions/README.md#sessions-outside-any-workspace)): it is where such a session finds the workspaces to open. Instance admins read anyone's.

| Field     | Source | Type   | Required | Description            |
|-----------|--------|--------|----------|------------------------|
| `user_id` | path   | `IDV7` | yes      | Identifier of the user |

The response's `memberships` list objects with `id`, `slug`, `name`, `url` (the workspace's web app address), `state` (`active`, `read_only` or `locked`), `is_admin` and `since`.

## PATCH /{id} — Update user

Partially updates a user's properties. Only provided fields are changed.

| Field            | Source | Type               | Required | Description                                                                   |
|------------------|--------|--------------------|----------|-------------------------------------------------------------------------------|
| `id`             | path   | `IDV7`             | yes      | Identifier of the user                                                        |
| `password`       | body   | `string`           | no       | New password                                                                  |
| `instance_admin` | body   | `bool`             | no       | Instance administrator flag                                                   |
| `active`         | body   | `bool`             | no       | Active flag                                                                   |
| `locale`         | body   | `string`           | no       | User locale (e.g. `fr_FR`)                                                    |
| `time_zone`      | body   | `string` or `null` | no       | IANA time zone (e.g. `Europe/Paris`); `null` clears it (the device's is used) |

Returns `404 Not Found` if the user does not exist, `422 Unprocessable Entity` if the password is invalid, or with a field error on `time_zone` for a time zone the tz database does not know.

Instance admins only, since it also changes passwords, the admin flag and the active flag: users change their own preferences with `PATCH /users/me`. Admins cannot lock themselves out: on their own account, `active` `false` is `409 SelfDeactivation` and `instance_admin` `false` is `409 SelfAdmin`, and nothing is changed.

Deactivating a user (`active` `false`) ends every session of theirs with the `account_deactivated` reason once the change is committed: their devices get `401 SessionEnded` and their sockets close with `4401`. A failure there is only logged: the [auth middleware](../../middlewares/auth/README.md) refuses an inactive user's session all the same.

## PATCH /me — Update my preferences

Changes the session user's own preferences; any authenticated user. Only provided fields are changed.

| Field       | Source | Type               | Required | Description                                                                                                         |
|-------------|--------|--------------------|----------|---------------------------------------------------------------------------------------------------------------------|
| `time_zone` | body   | `string` or `null` | no       | IANA time zone (e.g. `Europe/Paris`); `null` clears it (the device's is used)                                       |
| `locale`    | body   | `string`           | no       | A supported locale (`en_US`, `fr_FR`): the language of what the server writes for me (emails, `.ics` feeds, CalDAV) |

Returns the user. Fields left out are kept. An unknown time zone or locale is a `422` with a field error on `time_zone` or `locale`; `PATCH /{id}` checks the locale the same way. The change is recorded in the admin log (the user as actor) and sent to the user's other tabs as a [`user.updated`](../../../realtime/README.md#user-updates) frame.

`GET /users/{user_id}` and the session user (`POST`/`GET /sessions`) return `time_zone`, `null` when unset, and `locale` (the default one, `en_US`, when the user never chose).

## PATCH /{id}/names — Update user names in the instance

Updates the names a user has in the instance, outside any workspace. The body, but for the workspace, and the answer are those of [`PATCH /{id}/names/{workspace}`](#patch-idnamesworkspace--update-user-names).

Returns `404 Not Found` if the user does not exist.

## PATCH /{id}/names/{workspace} — Update user names

Updates user names for a workspace. An empty `{workspace}` path segment means instance-level names, kept for the clients released before `PATCH /{id}/names`. A `null` JSON field means no change, an empty string `""` removes the value.

When a workspace is specified, the user must be a member of that workspace. A `title` or a `nickname` set while that workspace does not use them (`workspace.civility`, `workspace.nicknames` off) is a `422` on the field; clearing them works.

| Field         | Source | Type       | Required | Description                                           |
|---------------|--------|------------|----------|-------------------------------------------------------|
| `id`          | path   | `IDV7`     | yes      | Identifier of the user                                |
| `workspace`   | path   | `NullIDV7` | yes      | Workspace identifier (empty for instance-level names) |
| `title`       | body   | `string`   | no       | Title (max 8 chars)                                   |
| `first_name`  | body   | `string`   | no       | First name (max 128 chars)                            |
| `middle_name` | body   | `string`   | no       | Middle name (max 128 chars)                           |
| `last_name`   | body   | `string`   | no       | Last name (max 128 chars)                             |
| `nickname`    | body   | `string`   | no       | Nickname (max 64 chars)                               |

Returns `404 Not Found` if the user does not exist or is not a member of the workspace.

## POST / — Create user

Instance admins create a user, add them to one or more workspaces and invite them, in one transaction: if any step fails, nothing is kept and no email is sent. Workspace admins add people to their own workspace with [`POST /workspaces/members`](../workspaces/README.md) instead.

| Field            | Source | Type     | Required | Description                                                                                               |
|------------------|--------|----------|----------|-----------------------------------------------------------------------------------------------------------|
| `email`          | body   | `string` | yes      | Email address (max 255 chars)                                                                             |
| `first_name`     | body   | `string` | yes      | First name (max 128 chars)                                                                                |
| `last_name`      | body   | `string` | yes      | Last name (max 128 chars)                                                                                 |
| `workspaces`     | body   | `uuid[]` | yes      | Workspaces the user joins as a member, 1 to 50; the invitation is for the first                           |
| `title`          | body   | `string` | no       | Title (max 8 chars)                                                                                       |
| `middle_name`    | body   | `string` | no       | Middle name (max 128 chars)                                                                               |
| `nickname`       | body   | `string` | no       | Nickname (max 64 chars)                                                                                   |
| `locale`         | body   | `string` | no       | Language of the account (e.g. `fr_FR`); default: the first workspace's `workspace.default_locale` setting |
| `instance_admin` | body   | `bool`   | no       | Make the user an instance administrator                                                                   |

The names are the user's instance names and their names in each workspace. The user has no password: they get the [invitation](../../../invitations/README.md) email to choose one ([`PATCH /activate`](#patch-activate--choose-the-password-of-an-invited-account)). A new instance administrator also gets the usual email about these rights.

Returns `201` with the user and, when the instance has mailing disabled, `activation_link`: the link to give them. An instance admin sends the invitation again, or gets the link again, with `POST /workspaces/admin/{id}/members/{user_id}/invitation`.

Errors, the ones of joining a workspace naming it in `details`:

- `409 Conflict`: a user with this email address already exists; they are not changed.
- `403 PlanQuota`: the users quota of a workspace's plan is reached.
- `422 InvalidRequest`, with a field error: an unknown or deleted workspace, or none (`workspaces`), an email address outside a workspace's [allowed email domains](../../../workspacesettings/README.md#sign-in-settings) (`email`), a title or nickname a workspace does not use, an unknown locale.

## POST /recover — Request password recovery

Sends a recovery email with a one-time token if the user exists and is eligible.

| Field   | Source | Type     | Required | Description        |
|---------|--------|----------|----------|--------------------|
| `email` | body   | `string` | yes      | User email address |

Also accepts an optional `x-busypeople-workspace` header ([`OptionalWorkspace`](../../middlewares/workspace/README.md)) to scope recovery to a workspace.

Eligibility rules (silent failures — no information is leaked):

- User must exist.
- Without workspace header: user must be an instance admin.
- With workspace header: user must be a workspace member.

Returns `501 Not Implemented` if mailing is disabled on the instance.

## PATCH /recover — Reset password with token

Consumes a one-time token from the recovery email and sets a new password, in the token's transaction: the password changes only with the token used. The browsers the user trusted to skip their [second factor](../../../mfa/README.md) are forgotten: whoever reset the password passes it again. Once committed, the user's cache entries are forgotten, so the next sign-in checks the new password. With `sign_out_other_sessions`, every session of the user ends with the `password_reset` reason in the same transaction; otherwise they stay signed in. The [account recovered mail](../../../mailing/README.md) says which.

| Field                     | Source | Type     | Required | Description                                                                                  |
|---------------------------|--------|----------|----------|----------------------------------------------------------------------------------------------|
| `password`                | body   | `string` | yes      | New password                                                                                 |
| `token`                   | body   | `string` | yes      | One-time token from mail                                                                     |
| `sign_out_other_sessions` | body   | `bool`   | no       | Sign out every session of the user (`false` when left out; the web form ticks it by default) |

| Status | Condition                                                                                           |
|--------|-----------------------------------------------------------------------------------------------------|
| `204`  | Password updated                                                                                    |
| `403`  | Invalid or malformed token                                                                          |
| `410`  | Expired or already-used token                                                                       |
| `422`  | Password rejected (empty, too short, too simple): `InvalidRequest` with a field error on `password` |

## GET /me/sessions — My sessions

Lists the caller's active sessions, in every workspace and outside any, by page, as `{list: [...]}`: the current session first, then the most recently used (then the newest, then by id, so pages follow each other). Pages follow the [`Range` pagination](../../route/README.md#pagination) (`Range: items=0-19`), 20 sessions without the header: `200` when they all fit on the first page, otherwise `206` with `Content-Range: items=<first>-<last>/<total>` and `Link` headers (the last page is a `206` too, without `rel="next"`), and `416 RangeNotSatisfiable` for a range past the end. Each is `{id, name, device_name, client, browser, os, ip, location, method, method_name, created, last_used_at, expires_at, workspace, current}`:

- `name` is the name the user gave the session ([`PATCH /sessions`](../sessions/README.md#patch---name-the-session)), `null` when none.
- `device_name` is the name of the device the session was opened on, as its app gave it in the `X-BusyPeople-Device` header at sign-in, then at each refresh ([sessions](../sessions/README.md#post---create-session)): "Desktop app 1.4.2 on macOS · Julien's MacBook Pro". `null` when none, always for a browser; the session's own name is `name`.
- `client` is `{kind, name, version}`: `kind` is `web`, `desktop`, `android`, `iphone`, `ipad`, `cli` or `unknown` (the list may grow: show an unknown value as unknown), `name` its name in the request's locale, `version` `null` when the client sent none. It comes from the `X-BusyPeople-Client` header at sign-in ([sessions](../sessions/README.md#post---create-session)).
- `browser` and `os` are read from the User-Agent ([useragent](../../../../../pkg/useragent/README.md)).
- `location` is `{country, region, city}` from [GeoIP](../../../geoip/README.md) at sign-in, `region` and `city` `null` with a country-only database.
- `workspace` is `{id, name, slug}`, `null` for a session outside any workspace.
- `current` marks the session making the request.

Unknown values are `null`, never empty strings. A `sessions.changed` [realtime](../../../realtime/README.md#session-changes) frame tells the user's sockets to read the list again.

## DELETE /me/sessions/{session_id} — End one of my sessions

Ends one of the caller's sessions: `ended_elsewhere` for another one, `signed_out` for the current one. Its sockets close with `4401` and its token answers `401 SessionEnded` with `data.end_reason`. `404` for a session that is not the caller's or already ended.

## DELETE /me/sessions — End my other sessions

Ends every session of the caller but the current one, in every workspace, with the `ended_elsewhere` reason, and answers `{ended}`, how many ended. Needs a recent sign-in (`403 RecentAuthRequired`).

## DELETE /{user_id}/sessions — Sign a user out

Ends every session of a user, in every workspace and outside any, with the `ended_by_admin` reason, by an instance admin, and answers `{ended}`, how many ended. Signing oneself out keeps the caller's current session. In one transaction: the sessions end, an [admin log](../../../adminlogs/README.md) entry is written (`update` on the user, metadata `sessions` `ended` and `count`), and when a session of another user ended, the `sessions_ended_by_admin` mail is queued. The devices get `401 SessionEnded` and their sockets close with `4401`. `404` for an unknown user.

Workspace admins sign a member out of their workspace only, with [`DELETE /workspaces/members/{user_id}/sessions`](../workspaces/README.md).

## PATCH /me/password — Change or set my password

Changes the caller's password, in one transaction: the new password is set, the browsers trusted to skip the [second factor](../../../mfa/README.md) are forgotten, and with `sign_out_other_sessions` every other session ends with the `password_changed` reason (the current one stays). Rate limited to 5 attempts.

An account without a password, one that signs in only with an identity provider or a workspace's directory (LDAP), sets a first one here: `current_password` is left out (it is ignored), and the session must have signed in recently (`403 RecentAuthRequired` otherwise: [`POST /sessions/reauth`](../sessions/README.md) with the provider, the directory password or a second factor first). The `password_added` mail tells the user, in the same transaction. The account can then also sign in with its email address and this password, where its workspace lets members sign in with a password; a directory account still signs in to its workspace through the directory.

| Field                     | Source | Type     | Required             | Description                                                                            |
|---------------------------|--------|----------|----------------------|----------------------------------------------------------------------------------------|
| `current_password`        | body   | `string` | yes, with a password | The current password; left out on an account without one                               |
| `password`                | body   | `string` | yes                  | The new password, checked against the `auth.password.*` settings                       |
| `sign_out_other_sessions` | body   | `bool`   | no                   | Sign out every other session (`false` when left out; the web form ticks it by default) |

| Status | Condition                                                                                                             |
|--------|-----------------------------------------------------------------------------------------------------------------------|
| `204`  | Password changed, or set                                                                                              |
| `403`  | `RecentAuthRequired`: a first password without a recent sign-in                                                       |
| `422`  | `InvalidRequest`: a field error on `current_password` (missing or wrong) or `password` (empty, too short, too simple) |
| `429`  | Too many attempts                                                                                                     |

## PATCH /activate — Choose the password of an invited account

An invited person (see [`POST /workspaces/members`](../workspaces/README.md)) consumes the one-time token of their invitation link (usage `activate`) to choose their password, which also activates their account. A confirmation mail is sent when mailing is enabled; it links to the workspace when the `x-busypeople-workspace` header is given. The person is then signed in: the answer is `{session, user}`, the session created in the same transaction as the activation, like [`POST /sessions`](../sessions/README.md) gives it, for the header's workspace (`session.workspace` `null` without it). In a workspace that requires a second factor, the session is `restricted` to adding one (`session.restricted` `mfa_enrollment`), as signing in would make it.

| Field      | Source | Type     | Required | Description                                    |
|------------|--------|----------|----------|------------------------------------------------|
| `password` | body   | `string` | yes      | Password to set                                |
| `token`    | body   | `string` | yes      | One-time token of the invitation               |
| `long`     | body   | `bool`   | no       | Open a long session, as `long` when signing in |

| Status | Condition                                                                                           |
|--------|-----------------------------------------------------------------------------------------------------|
| `200`  | Password set, account activated, session opened                                                     |
| `401`  | Invalid or malformed token                                                                          |
| `410`  | Expired or already-used token                                                                       |
| `422`  | Password rejected (empty, too short, too simple): `InvalidRequest` with a field error on `password` |

## Dependencies

| Dependency                                                  | Description                                                    |
|-------------------------------------------------------------|----------------------------------------------------------------|
| [`auth.Handler`](../../../auth/README.md)                   | Authentication logic, sessions list and ending sessions        |
| [`AdminLogs`](../../../adminlogs/README.md)                 | Admin log entries of the users signed out by an instance admin |
| [`Signin`](../../../signin/README.md)                       | Names of the sign-in methods of the sessions list              |
| [`db.Handler`](../../../db/README.md)                       | Database access                                                |
| [`mailing.Handler`](../../../mailing/README.md)             | Email sending                                                  |
| [`users.Handler`](../../../users/README.md)                 | User operations                                                |
| [`Workspaces`](../../../workspaces/README.md)               | Memberships, and adding the users created                      |
| [`Invitations`](../../../invitations/README.md)             | Invites the users created                                      |
| [`WorkspaceSettings`](../../../workspacesettings/README.md) | Default language of the users created                          |
| [`WorkHours`](../../../workhours/README.md)                 | Time zone of the password reset mail                           |
| [`MFA`](../../../mfa/README.md)                             | Second factor requirement, trusted browsers, `mfa_enabled`     |
| `*zap.Logger`                                               | Structured logging                                             |
| [`rest.Server`](../../README.md)                            | HTTP server for route registration                             |

## fx integration

```go
fx.New(
    users.Module,
    // ...
)
```
