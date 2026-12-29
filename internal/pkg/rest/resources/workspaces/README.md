# resources/workspaces

REST endpoints for workspace management.

## Overview

The `workspaces` resource exposes endpoints for creating, retrieving, updating, deleting and restoring workspaces.

## Endpoints

| Method | Path                                                  | Auth                                                                   | Status | Description                                                                                                                                                                                                                                                 |
|--------|-------------------------------------------------------|------------------------------------------------------------------------|--------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| GET    | `/workspaces`                                         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `200`  | List/search workspaces; `deleted=true` gives deleted ones only, `false` those in use only; in use first, then deleted, each by slug                                                                                                                         |
| PATCH  | `/workspaces`                                         | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Change the session workspace's name and description                                                                                                                                                                                                         |
| GET    | `/workspaces/{id}`                                    | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)           | `200`  | Get workspace by ID                                                                                                                                                                                                                                         |
| GET    | `/workspaces/by_slug/{slug}`                          | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)           | `200`  | Get workspace by slug                                                                                                                                                                                                                                       |
| GET    | `/workspaces/settings`                                | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | List workspace settings                                                                                                                                                                                                                                     |
| PATCH  | `/workspaces/settings`                                | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Change workspace settings                                                                                                                                                                                                                                   |
| GET    | `/workspaces/domains`                                 | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | List the workspace's domains                                                                                                                                                                                                                                |
| POST   | `/workspaces/domains`                                 | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `201`  | Add a domain, pending until verified                                                                                                                                                                                                                        |
| POST   | `/workspaces/domains/{domain_id}/verify`              | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Verify a domain from its DNS TXT record                                                                                                                                                                                                                     |
| DELETE | `/workspaces/domains/{domain_id}`                     | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Remove a domain                                                                                                                                                                                                                                             |
| GET    | `/workspaces/connections`                             | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | List the workspace's identity providers                                                                                                                                                                                                                     |
| POST   | `/workspaces/connections`                             | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `201`  | Add an identity provider                                                                                                                                                                                                                                    |
| PATCH  | `/workspaces/connections/{connection_id}`             | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Change an identity provider                                                                                                                                                                                                                                 |
| POST   | `/workspaces/connections/{connection_id}/test`        | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Test an LDAP identity provider's directory                                                                                                                                                                                                                  |
| DELETE | `/workspaces/connections/{connection_id}`             | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Remove an identity provider                                                                                                                                                                                                                                 |
| GET    | `/workspaces/plan`                                    | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | The workspace's plan: features, limits on settings, quotas and usage                                                                                                                                                                                        |
| GET    | `/workspaces/work-hours`                              | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Working days and hours, time zone, restrictions and exempt members ([workhours](../../../workhours/README.md))                                                                                                                                              |
| PUT    | `/workspaces/work-hours`                              | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Set the working ranges by week day (`schedule`) and the exempt members (`exempt`)                                                                                                                                                                           |
| GET    | `/workspaces/groups`                                  | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | List groups, by name                                                                                                                                                                                                                                        |
| POST   | `/workspaces/groups`                                  | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `201`  | Create a group                                                                                                                                                                                                                                              |
| GET    | `/workspaces/groups/{group_id}`                       | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Get a group                                                                                                                                                                                                                                                 |
| PATCH  | `/workspaces/groups/{group_id}`                       | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Rename a group or change its description                                                                                                                                                                                                                    |
| DELETE | `/workspaces/groups/{group_id}`                       | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Delete a group                                                                                                                                                                                                                                              |
| GET    | `/workspaces/groups/{group_id}/members`               | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | List a group's members                                                                                                                                                                                                                                      |
| POST   | `/workspaces/groups/{group_id}/members`               | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Add members to a group                                                                                                                                                                                                                                      |
| DELETE | `/workspaces/groups/{group_id}/members/{user_id}`     | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Remove a member from a group                                                                                                                                                                                                                                |
| GET    | `/workspaces/members`                                 | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Search workspace members                                                                                                                                                                                                                                    |
| GET    | `/workspaces/activity`                                | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | What changed, newest first (paginated, `since`): tasks created, completed and reopened, sprints started and closed, milestones completed in my projects; pages created and published I can open; members who joined (see [pulse](../../../pulse/README.md)) |
| GET    | `/workspaces/principals?q=&limit=`                    | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Search what access can be granted to: members, groups, projects the caller sees, chats it takes part in and public channels (not direct ones), up to `limit` (10, at most 50) of each, with the workspace members count                                     |
| GET    | `/workspaces/members_batch`                           | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Batch fetch workspace members by id                                                                                                                                                                                                                         |
| GET    | `/workspaces/members/{user_id}`                       | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Get workspace member by id                                                                                                                                                                                                                                  |
| POST   | `/workspaces`                                         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `201`  | Create a workspace                                                                                                                                                                                                                                          |
| PATCH  | `/workspaces/{id}`                                    | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `200`  | Update a workspace                                                                                                                                                                                                                                          |
| DELETE | `/workspaces/{id}`                                    | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `204`  | Delete a workspace: hidden from its members at once, purged after the purge delay                                                                                                                                                                           |
| POST   | `/workspaces/{id}/restore`                            | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `200`  | Restore a deleted workspace before its purge                                                                                                                                                                                                                |
| POST   | `/workspaces/members`                                 | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `201`  | Add a member by email address, inviting new people, with the projects and groups they join                                                                                                                                                                  |
| PATCH  | `/workspaces/members/me`                              | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Change my own position in the workspace                                                                                                                                                                                                                     |
| PATCH  | `/workspaces/members/{user_id}`                       | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Change a member's workspace names and position                                                                                                                                                                                                              |
| PUT    | `/workspaces/members/me/picture`                      | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | Set my profile picture (the raw image as the body)                                                                                                                                                                                                          |
| DELETE | `/workspaces/members/me/picture`                      | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `204`  | Remove my profile picture                                                                                                                                                                                                                                   |
| PUT    | `/workspaces/members/{user_id}/picture`               | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Set a member's profile picture; they are notified                                                                                                                                                                                                           |
| DELETE | `/workspaces/members/{user_id}/picture`               | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Remove a member's profile picture; they are notified                                                                                                                                                                                                        |
| GET    | `/workspaces/emoji`                                   | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`  | List the custom emoji, by shortcode                                                                                                                                                                                                                         |
| PUT    | `/workspaces/emoji/{shortcode}`                       | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `201`  | Add a custom emoji (the raw image as the body): admins, or members when the workspace lets them                                                                                                                                                             |
| DELETE | `/workspaces/emoji/{shortcode}`                       | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `204`  | Delete a custom emoji: admins any, members their own when the workspace lets them                                                                                                                                                                           |
| DELETE | `/workspaces/members/{user_id}`                       | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Remove a member (not an admin)                                                                                                                                                                                                                              |
| DELETE | `/workspaces/members/{user_id}/sessions`              | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Sign a member out of the workspace: `{ended}`                                                                                                                                                                                                               |
| DELETE | `/workspaces/members/me/data`                         | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `204`  | Erase my data from the workspace, confirmed with its slug (see [Erasure](#erasure)); allowed in read-only and locked workspaces                                                                                                                             |
| POST   | `/workspaces/members/{user_id}/invitation`            | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Resend an invitation, once an hour                                                                                                                                                                                                                          |
| PUT    | `/workspaces/admins/{user_id}`                        | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Grant workspace admin                                                                                                                                                                                                                                       |
| DELETE | `/workspaces/admins/{user_id}`                        | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Revoke workspace admin                                                                                                                                                                                                                                      |
| PUT    | `/workspaces/admin/{id}/members/{user_id}`            | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `204`  | Add member (instance admin)                                                                                                                                                                                                                                 |
| DELETE | `/workspaces/admin/{id}/members/{user_id}`            | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `204`  | Remove member (instance admin)                                                                                                                                                                                                                              |
| DELETE | `/workspaces/admin/{id}/members/{user_id}/data`       | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `204`  | Erase a member's data (instance admin, see [Erasure](#erasure))                                                                                                                                                                                             |
| POST   | `/workspaces/admin/{id}/members/{user_id}/invitation` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `200`  | Resend an invitation, once an hour (instance admin)                                                                                                                                                                                                         |
| PUT    | `/workspaces/admin/{id}/admins/{user_id}`             | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `204`  | Grant admin (instance admin)                                                                                                                                                                                                                                |
| DELETE | `/workspaces/admin/{id}/admins/{user_id}`             | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)       | `204`  | Revoke admin (instance admin)                                                                                                                                                                                                                               |

## GET /settings, PATCH /settings — Workspace settings

`GET` returns every [workspace setting](../../../workspacesettings/README.md) of the session workspace: key, kind (`int`, `bool` or `string`), translated title and description, effective value, default, bounds (`min`, and `max` from the instance cap, lowered by the plan) whether the workspace customized it, its `category`, `format` for a string edited in a particular way (`domains`: domain names separated by commas; `timezone`: an IANA time zone), and `values` for a string taking only fixed values (`value` and translated `label`, such as the locales of `general.default_locale`), for clients to offer and complete. `categories` lists the categories of the settings returned (key, translated title and description), in display order, to show them in sections. For the workspace's [plan](../plans/README.md): `feature` names the plan feature that gates a setting, `available` is false when the plan leaves it out or the instance turned it off (the setting then reads as off), with `unavailable_reason` `plan` or `instance`, and `plan_max` is the plan's limit on an int setting. Workspace admins also get `instance_contact`: how to reach the instance administrators (an email address, a phone number...), from the instance setting `common.admin_contact` ([settings](../../../settings/README.md)). It is left out for other members, so that they do not all reach out, and when the instance gives no contact. Workspace admins also get `excluded_members` on `auth.allowed_email_domains`: how many active members (bots left out) have an email outside the domains, and can no longer sign in.

`PATCH` takes `{"settings": {"<key>": "<value>" | null}}` (1 to 50 keys); `null` resets a setting to its default. Every change is validated before any is applied. An unknown key or an invalid value is a `400` with a field error on `settings.<key>`; turning on a feature or going above a limit the plan does not allow is a `403 PlanLimit`. Allowed email domains that leave out the email of the admin saving them are a `422 SelfExcluded`. Turning on `auth.mfa_required` while the admin saving it has no second factor is a `422 MfaNotSetUp`. Turning on a sign-in method the instance turned off (`auth.methods.<provider>`) is a `400` with a field error, and turning `auth.methods.password` off is a `422 PasswordOffRefused` unless the admin is signed in with one of the workspace's [identity providers](#identity-providers) that can sign in: it would lock every member out. Off, passwords come back on their own while none of them can sign in. Returns the settings after the change, with `excluded_members` as `GET` gives it.

With `?dry_run=true`, the changes are checked the same way (errors included) and the settings come back as they would be, with `excluded_members` counted on the new domains, but nothing is saved: the web app warns before saving domains that exclude members.

## Domains

A workspace proves it owns a domain with a DNS TXT record ([domains](../../../domains/README.md)); a verified domain lets the workspace's own [identity providers](#identity-providers) sign in the emails of that domain.

- `GET /domains` lists them, by name: `id`, `domain` (lowercase, IDN as punycode), `status` (`pending`, `verified` or `suspended`), `record_name` and `record_value` (the TXT record to add), `created`, `verified_at`, `last_checked_at`, `suspended_at`.
- `POST /domains` takes `{"domain": "example.com"}` and answers `201` with the domain, pending. Not a domain name, or more than 20 domains, is a `422 InvalidRequest` with a field error on `domain`; a domain the workspace added already is `409 Conflict`.
- `POST /domains/{domain_id}/verify` looks up the TXT record: found, the domain is verified (`200`). Not found, or the DNS did not answer (with a detail), is `422 DomainNotVerified`; a domain another workspace verified is `409 DomainTaken`. Rate-limited to 20 a minute. Verifying a suspended domain whose record is back resumes it.
- `DELETE /domains/{domain_id}` removes it (`204`).

A domain of another workspace is `404 Not Found`. Verified domains are checked again daily: one whose record is gone is `suspended` (it no longer counts), and back to `pending` after a week.

## Identity providers

A workspace's own identity providers (single sign-on, [connections](../../../connections/README.md)): OpenID Connect, SAML 2.0 and LDAP directories. Members sign in with one that is on and available; it signs in only the emails of the workspace's [verified domains](#domains).

- `GET /connections` lists them, oldest first: `id`, `kind` (`oidc`, `saml` or `ldap`), `name`, `enabled`, `available` and `unavailable_reason` (`plan`: the plan does not include `sso`; `instance`: the instance turned it off), `callback_url` (the redirect URL to register at the identity provider; for SAML, the assertion consumer service URL; empty for LDAP), `oidc` (`issuer`, `client_id`, `has_client_secret`, `email_claim`; the secret never comes back), `saml` (`metadata_url`, `has_metadata_xml`, `email_attribute`, and what to register at the identity provider: `entity_id` and `sp_metadata_url`, the connection's metadata), `ldap` (`url`, `start_tls`, `has_ca_cert`, `bind_dn`, `has_bind_password`, `base_dn`, `user_filter`, `email_attribute`; the password never comes back), `created`, `updated`.
- `POST /connections` takes `{"kind": "oidc", "name", "enabled", "oidc": {"issuer", "client_id", "client_secret", "email_claim"}}`, `{"kind": "saml", "name", "enabled", "saml": {"metadata_url" or "metadata_xml", "email_attribute"}}`, or `{"kind": "ldap", "name", "enabled", "ldap": {"url", "start_tls", "ca_cert", "bind_dn", "bind_password", "base_dn", "user_filter", "email_attribute"}}`, and answers `201`. The configuration of the kind is required (an OpenID Connect secret, an LDAP service account's password too), another kind's is refused. See [connections](../../../connections/README.md#configuration-of-an-ldap-connection) for the LDAP fields.
- `PATCH /connections/{connection_id}` takes `name`, `enabled`, and `oidc`, `saml` or `ldap` as the connection's kind (replaced whole; an empty `client_secret` or `bind_password` keeps the current one).
- `POST /connections/{connection_id}/test` checks an LDAP connection's directory now, from the server: TLS, the service account and the base DN, then, with `{"email"}`, looks the user up without signing in. It answers `200` with `ok`, `error` when it failed (`unreachable`, `bind`, `base_dn`, or `user_not_found` when no single user matches the email) and `user` (`dn`, `id`, `email`) when found. The directory must be reachable from the server: this proves it. Another kind of connection is `404 Not Found`. Rate limited to 20 requests a minute.
- `DELETE /connections/{connection_id}` removes it with the identities linked at it (`204`).

The issuer's discovery document, the SAML metadata, or the LDAP directory, is read when it changes, or when the provider is turned on: one that cannot be read is a `422 InvalidRequest` with a field error on `oidc.issuer`, `saml.metadata_url` or `saml.metadata_xml`, or `ldap.url` (unreachable over TLS), `ldap.bind_dn` (the service account refused) or `ldap.base_dn`; another invalid field (an issuer that is not HTTPS, a missing secret, ...) is one on that field, and more than 10 is one on `name`. Turning one on while the plan does not include `sso` is `403 PlanLimit`, while the instance turned it off `403 Forbidden`. Turning one off or removing it ends the sessions opened with it at their next request. Another workspace's is `404 Not Found`. Each change is recorded in the admin log, never a secret or key. A SAML connection gets its own key pair, which signs its requests and decrypts encrypted assertions.

## GET /plan — Workspace plan

Workspace admins only. Returns what the session workspace's [plan](../plans/README.md) allows, to show on its settings page:

- `plan`: its `name` and `description`; `null` without a plan (self-hosted instances), when every feature is included and nothing is limited.
- `features`: every feature a plan can include (key, translated title and description) and whether the workspace's plan does (`included`, always true without a plan). Settings name the feature that gates them in their `feature`.
- `limits`: every limit a plan can set on workspace settings, with the plan's `value` (`null`: not limited).
- `quotas`: the usage quotas, each with a translated `title`, a `unit` (`count`, `bytes` or `seconds`), the plan's `limit` (`null`: unlimited) and what the workspace `used`, counted as the quota itself counts it: `users` (active members), `storage` (bytes of its files, pending ones at their declared size), `messages`, `projects`, `documents` (user-facing ones), `call_time` (this calendar month, UTC, in seconds) and `call_participants` (per call: no `used`).

## GET / — List workspaces

Returns a paginated list of workspaces with optional filters. Deleted workspaces waiting for their purge are listed too, with `deleted_at` (the only endpoint that returns them).

| Field  | Source | Type     | Required | Description                     |
|--------|--------|----------|----------|---------------------------------|
| `name` | query  | `string` | no       | Partial match on workspace name |
| `slug` | query  | `string` | no       | Partial match on workspace slug |

Supports pagination via the `Range` header.

## GET /{id} — Get workspace by ID

Retrieves a workspace by its unique identifier.

| Field | Source | Type   | Required | Description                 |
|-------|--------|--------|----------|-----------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the workspace |

Returns `404 Not Found` if the workspace does not exist or is disabled.

## GET /by_slug/{slug} — Get workspace by slug

Retrieves a workspace by its slug, with `sign_in`, how its login page lets people sign in, in display order:

- `password`: whether members sign in with their email and password;
- `providers`: the social providers the workspace allows, those the instance offers and the workspace did not turn off (`{id, name, start_url}`; `start_url` starts the [sign-in](../../../signin/README.md#flow));
- `connections`: the workspace's own identity providers that can sign in (`{id, kind, name, start_url}`, `kind` `oidc`, `saml` or `ldap`; an LDAP one has no `start_url`: it signs in from the email and password form, with its `id` as `connection` of [`POST /sessions`](../sessions/README.md#sign-in-at-an-ldap-directory).

| Field  | Source | Type     | Required | Description           |
|--------|--------|----------|----------|-----------------------|
| `slug` | path   | `string` | yes      | Slug of the workspace |

Returns `404 Not Found` if the workspace does not exist or is disabled.

## POST / — Create workspace

Creates a new workspace. Optionally accepts a slug; if not provided, one is generated from the name.

| Field         | Source | Type       | Required | Description                                                                                                                                             |
|---------------|--------|------------|----------|---------------------------------------------------------------------------------------------------------------------------------------------------------|
| `name`        | body   | `string`   | yes      | Workspace name (max 64 chars)                                                                                                                           |
| `slug`        | body   | `string`   | no       | Workspace slug, generated from name if omitted (max 128 chars, see [`slugs`](../../../../../pkg/slugs/README.md))                                       |
| `description` | body   | `string`   | no       | Workspace description                                                                                                                                   |
| `plan`        | body   | `NullIDV7` | no       | Plan identifier to assign to the workspace                                                                                                              |
| `storage`     | body   | `NullIDV7` | no       | Storage identifier to assign. Omitted or `null` → instance default storage; while there is none, the first one created later. Immutable after creation. |
| `no_storage`  | body   | `bool`     | no       | Create it without a storage, even when the instance has a default one: it takes no file until one is assigned, once; not with `storage`                 |
| `locale`      | body   | `string`   | no       | Default language of the workspace (its `workspace.default_locale` setting), a supported locale such as `fr_FR`; default: `en_US`                        |

Returns `400 Bad Request` if the slug is invalid, `422 Unprocessable Entity` if the storage id does not exist or comes with `no_storage`, or if the locale is unknown (a field error on `locale`: nothing is created), `409 Conflict` if the slug is already taken.

`locale` is set in the transaction that creates the workspace, and recorded like the same change made by its admins in the [settings](#get-settings-patch-settings--workspace-settings): an instance admin who is not a member can create a workspace whose invitations are in French from the first one. Its default channel is named in that language too.

The answer carries `locale`, the workspace's default language, as do those of `PATCH /{id}` and `GET /` (instance admins). The other routes returning a workspace, some of them public, leave it out.

## PATCH / — Update the session workspace

Workspace admins change the name and description of their workspace (the `x-busypeople-workspace` header). A field left out (or `null`) is unchanged.

| Field         | Source | Type     | Required | Description                                                |
|---------------|--------|----------|----------|------------------------------------------------------------|
| `name`        | body   | `string` | no       | New workspace name (trimmed, 1..64 chars): cannot be blank |
| `description` | body   | `string` | no       | New workspace description; an empty string clears it       |

The slug cannot be changed here: it is part of the workspace's URL, so changing it breaks every link to the workspace, and stays with instance admins (`PATCH /{id}`). Returns the workspace; `422` for a blank or too long name.

## PATCH /{id} — Update workspace

Updates an existing workspace's properties. Only provided fields are updated.

| Field         | Source | Type       | Required | Description                                                                                              |
|---------------|--------|------------|----------|----------------------------------------------------------------------------------------------------------|
| `id`          | path   | `IDV7`     | yes      | Identifier of the workspace to update                                                                    |
| `name`        | body   | `string`   | no       | New workspace name (max 64 chars)                                                                        |
| `slug`        | body   | `string`   | no       | New workspace slug (max 128 chars)                                                                       |
| `description` | body   | `string`   | no       | New workspace description; an empty string clears it                                                     |
| `plan`        | body   | `NullIDV7` | no       | Plan identifier to assign                                                                                |
| `remove_plan` | body   | `bool`     | no       | Remove the assigned plan                                                                                 |
| `storage`     | body   | `NullIDV7` | no       | Storage identifier to assign. Only allowed when the workspace currently has no storage; sticky once set. |
| `state`       | body   | `string`   | no       | `active`, `read_only` or `locked`: what members may still do (see below)                                 |
| `locale`      | body   | `string`   | no       | New default language (the `workspace.default_locale` setting), such as `fr_FR`                           |

Returns:
- `404 Not Found` if the workspace does not exist.
- `409 Conflict` if the slug is already taken **or** the workspace already has a storage assigned.
- `422 Unprocessable Entity` if the storage id does not exist, the slug is not a valid slug, or the locale is unknown (a field error on `locale`: nothing is changed).

A deleted workspace is a `404`.

`state` sets what the workspace's members may still do (see [workspaces](../../../workspaces/README.md#states)): `read_only` lets them read and export and keep their reading state, `locked` only lets them leave with their data. Their workspace-scoped routes answer `403 WorkspaceReadOnly` or `403 WorkspaceLocked` for what the state refuses (see [the workspace middleware](../../middlewares/workspace/README.md#workspace-states)), and their sockets get a `workspace.state` frame at once. Every workspace returned carries its `state`.

A workspace a SaaS manages (see [the saas resource](../saas/README.md)) is refused with `403 SaaSManaged` here, and by `DELETE /{id}` and `POST /{id}/restore`, deleted or not: the SaaS changes it. Instance admin outputs carry `managed` to tell those apart. Their members, admins and settings are still managed in the workspace.

## DELETE /{id} — Delete workspace

Deletes a workspace (see [workspaces](../../../workspaces/README.md#deletion)). Its members lose it at once: it is not found any more, wherever they come from (REST, MCP, CalDAV, calendar feeds), and their live connections close. Its data, files and memberships are kept, and it can be restored, for the instance's purge delay (the `workspaces.purge_days` instance setting, 30 days by default); then [workspacepurge](../../../workspacepurge/README.md) deletes it for good. Its slug stays taken until then.

| Field | Source | Type   | Required | Description                 |
|-------|--------|--------|----------|-----------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the workspace |

Returns `204`, also for a workspace already deleted; `404` for an unknown one.

## POST /{id}/restore — Restore workspace

Brings back a deleted workspace as it was, with its members, data and files, and returns it.

| Field | Source | Type   | Required | Description                 |
|-------|--------|--------|----------|-----------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the workspace |

Returns:
- `200` with the workspace, also for a workspace in use (nothing changes).
- `404 Not Found` for an unknown or purged workspace.
- `409 Conflict` for a workspace deleted longer ago than the purge delay: it is due for the purge.

## Groups

The pages a group's members read first, `/workspaces/groups/{group_id}/start-here`, are served by the [documents resource](../documents/README.md#pages-to-read-first).

Groups of members ([groups](../../../groups/README.md)) that workspace admins manage, to grant access to documents at once. Any member lists and reads them (`GET /groups?text=` by name, paginated; each with `members_count`, its active members), to grant access or mention them. Workspace admins create them (`name`, unique whatever its case, 1 to 128 characters; optional `description`; optional first `members`), rename them or change their description (an empty one clears it), delete them, and add (`{"users": [...]}`, up to 500 at once, active members only, `422` otherwise) or remove members. `GET /groups/{group_id}/members` returns the active members as member outputs with `added_on`, oldest first. A group of another workspace is a `404`; a used name a `409` with a field error on `name`.

## GET /members — Search workspace members

Returns a paginated list of active members of the workspace identified by the `x-busypeople-workspace` header. Available to any active member of that workspace.

| Field                  | Source | Type        | Required | Description                                                                                                                                                                                                                                                                                                                                    |
|------------------------|--------|-------------|----------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `text`                 | query  | `string`    | no       | At least 3 characters, split on spaces into words: each word is found anywhere inside the first name, last name, email or nickname (as returned), ignoring case and accents (`jerome` finds `Jérôme`; `crou julien` finds Julien Crouzet). Without `order`, members where a word starts a field, or a word within it, come first, then by name |
| `email`                | query  | `string`    | no       | Exact email match (lowercased + trimmed)                                                                                                                                                                                                                                                                                                       |
| `admin`                | query  | `bool`      | no       | If true, only return workspace admins                                                                                                                                                                                                                                                                                                          |
| `order`                | query  | `string`    | no       | `name` (last then first name, the default), `joined` (newest first) or `admins_first` (admins, then by name)                                                                                                                                                                                                                                   |
| `not_in_group`         | query  | `IDV7`      | no       | Leaves out the members of this group (Groups page)                                                                                                                                                                                                                                                                                             |
| `not_in_project`       | query  | `IDV7`      | no       | Leaves out the members of this project, its own and its group's (a project's Members page)                                                                                                                                                                                                                                                     |
| `not_in_project_group` | query  | `IDV7`      | no       | Leaves out the members of this project group (a group's Members page)                                                                                                                                                                                                                                                                          |
| `not_in_chat`          | query  | `IDV7`      | no       | Leaves out the participants of this chat (adding people to it)                                                                                                                                                                                                                                                                                 |
| `kind`                 | query  | `string`    | no       | `person` keeps people only, `bot` [integrations' bots](../../../integrations/README.md#bots) only; both when left out. A bot's text search matches its handle, never an email                                                                                                                                                                  |
| `can_join_calls`       | query  | `bool`      | no       | Only the bots that can be invited to calls now (`bot.can_join_calls`); none while integrations are off                                                                                                                                                                                                                                         |
| `exclude`              | query  | `IDV7` (×N) | no       | Leaves out these users, up to 100 (picks not saved yet: project creation, event guests)                                                                                                                                                                                                                                                        |

Supports pagination via the `Range` header. Removed members are left out. Each result reports the user identity, their workspace admin flag, the date they joined, the effective names (`title`, `first_name`, `middle_name`, `last_name`, `nickname`: workspace-specific overrides instance-level, empty strings indicate no value), `time_zone`, `position`, `account` and `removed`:

- `time_zone` is the member's profile time zone (IANA name, such as `Europe/Paris`), the one their session gets; null when they never set one.
- `effective_locale` and `effective_time_zone` are only there for an [integration's token](#integrations).
- `position` is the member's position in the workspace ("Designer"), null without one. The search text matches it too.

- `account` is about the instance account: `active`, `pending` (invited, never set a password: cannot sign in yet) or `disabled` (an instance admin disabled it: cannot sign in).
- `kind` is `person`, or `bot` for an [integration's bot](../../../integrations/README.md#bots). A bot has an empty `email`, its `account` is `active`, and its `bot` block gives its integration: `integration`, `handle`, `summary` and `description` (in the request's locale, else in English), `homepage_url`, `documentation_url`, `terms_url`, `privacy_url`, `publisher` (`{name, url}`) and `support` (`{url, email}`), both `null` for an integration added before manifests had to name them, `logo_url`, `added_by`, `added_at`, `removed` (its integration was removed: show it as a removed bot), `can_message` (it is set up, integrations are on and it may post, `chats:write`), `direct_chats_read_only` (it only sends messages: nobody can write to it in a [direct chat](../../../chats/README.md#bots-that-only-send)), `mentionable` (it is set up, integrations are on and it hears `bot.mentioned`: mentioning it asks it something) and `can_join_calls` (it is set up, integrations are on and it hears `call.invited`: it can be invited to [calls](../../../chats/README.md#bots-in-calls)). Removed bots are not members anymore, so `GET /members` and `GET /principals` never return them; mention suggestions offer the bots `mentionable`, by their `handle` (the text search matches it). `GET /members`, `GET /members_batch`, `GET /members/{user_id}` and `GET /principals` fill it.
- `removed` is true for a member removed from the workspace; only `GET /members_batch` and `GET /members/{user_id}` return them, so that content they wrote can show them as a deleted user.

A bot is managed by its integration, not as a person: granting or revoking its admin rights, changing its names or picture, resending its invitation, removing it or erasing its data is `409` `ManagedByIntegration`, on the instance admin routes too.

For project-scoped membership use [`GET /projects/{id}/members`](../../../projects/README.md) — that route reports project-level admin flags, which this one cannot do without conflating the two `is_admin` columns.

## GET /members_batch — Batch fetch workspace members by id

Resolves a list of user ids against the session workspace in a single round-trip. Same visibility model as `GET /members/{user_id}` — any active member of the workspace identified by `x-busypeople-workspace` may call it.

| Field     | Source | Type        | Required | Description                                                                       |
|-----------|--------|-------------|----------|-----------------------------------------------------------------------------------|
| `user_id` | query  | `IDV7` (×N) | yes      | User ids to look up (repeat the param: `?user_id=a&user_id=b...`). 1–50 per call. |

Removed members are returned, with `removed: true`. Unknown and never-member ids are silently skipped — the response simply has fewer entries than the input. Callers diff against their input list if they need to surface missing users. The route is NOT paginated; the input slice caps the result size.

Returns:

- `200 OK` with `{ "list": [...] }` (same shape as `GET /members`, never carries `Range`/`Content-Range` headers).
- `422 Unprocessable Entity` when `user_id` is empty or exceeds the per-request cap of 50.

## GET /members/{user_id} — Get workspace member

Returns identity, name fields and the workspace admin flag for one member of the session workspace identified by the `x-busypeople-workspace` header. Available to any active member of that workspace.

| Field     | Source | Type   | Required | Description            |
|-----------|--------|--------|----------|------------------------|
| `user_id` | path   | `IDV7` | yes      | Identifier of the user |

A removed member is returned, with `removed: true`. Returns `404 Not Found` if the user never was a member of the session workspace (or does not exist) — the same response in both cases avoids leaking membership of other workspaces.

## POST /members — Add workspace member

Workspace admins add a person by email address, in one transaction. Requires `x-busypeople-workspace` header.

| Field         | Source | Type     | Required | Description                                                                            |
|---------------|--------|----------|----------|----------------------------------------------------------------------------------------|
| `email`       | body   | `string` | yes      | Email address of the person to add                                                     |
| `first_name`  | body   | `string` | yes      | Workspace first name (1..128 chars)                                                    |
| `last_name`   | body   | `string` | yes      | Workspace last name (1..128 chars)                                                     |
| `title`       | body   | `string` | no       | Workspace title, the civility (max 8 chars)                                            |
| `middle_name` | body   | `string` | no       | Workspace middle name (max 128 chars)                                                  |
| `nickname`    | body   | `string` | no       | Workspace nickname (max 64 chars)                                                      |
| `locale`      | body   | `string` | no       | Language of a new account; default: the workspace's `workspace.default_locale` setting |
| `admin`       | body   | `bool`   | no       | Make the member a workspace admin                                                      |
| `position`    | body   | `string` | no       | Position in the workspace (100 characters at most); set for an existing account too    |
| `projects`    | body   | `uuid[]` | no       | Projects of the workspace, not archived, the member joins (as a member); at most 50    |
| `groups`      | body   | `uuid[]` | no       | Groups of the workspace the member joins; at most 50                                   |

- **Existing account:** added with these workspace names; `locale` is ignored (it is the account's). It gets the "added to workspace" mail.
- **Unknown address:** an account is created without a password, with these names as its instance names too, and the given language (else the workspace's default). It is added like an existing one.
- Whoever has no password yet (new account, or an account invited before that never activated) gets an **invitation** mail instead, linking to `https://<slug>.<app_domain>/activate/<token>?locale=<locale>` (the account's language, for the page to show in it before they sign in) to choose a password ([`PATCH /users/activate`](../users/README.md)). The token lasts as long as the instance's one-time tokens, and is reused while valid.
- When the instance has **mailing disabled**, no mail is sent and the response carries `activation_link`, for a member who has no password yet: the admin gives it to them.
- A **removed** member is brought back: their names and project and chat memberships were kept.
- **Projects and groups** are checked first: an unknown, archived or other workspace's project is a `422` on `projects`, an unknown or other workspace's group a `422` on `groups`. The member joins them in the same transaction: all or nothing. Projects joined this way send no mail of their own: the invitation, or the "added to workspace" mail, lists them; nor does anything project-related reach someone before they set their password.

Returns `201` with the member (same shape as `GET /members/{user_id}`, plus `activation_link`, and `projects` (`{id, slug, name}`) and `groups` (`{id, name}`) joined). A `title` or `nickname` the workspace does not use (`workspace.civility`, `workspace.nicknames` off) is a `422` on the field. Errors: `409 Conflict` already an active member, `403 PlanQuota` the plan's users quota is reached, `422 Invalid request` invalid names (field error on the field), email address or locale, or an email address outside the workspace's [allowed email domains](../../../workspacesettings/README.md#sign-in-settings) (field error on `email`).

## PATCH /members/{user_id} — Update workspace member

Changes the workspace names and the position of an active member: `title`, `first_name`, `middle_name`, `last_name`, `nickname`, `position`. A name left out (or `null`) is unchanged; an empty string clears it, except `first_name` and `last_name`, which cannot be cleared (`422`). A `title` or a `nickname` set while the workspace does not use them (`workspace.civility`, `workspace.nicknames` off) is a `422` on the field; clearing them works. `position` left out is unchanged; `null` or an empty string clears it. Returns the member; `404` if they are not an active member.

## PATCH /members/me — Update my position

Any active member changes their own `position` in the session workspace (their names stay for workspace admins). Returns them as a member.

The position is plain text on one line: it is trimmed, and its whitespace runs, line breaks included, become one space; 100 characters at most (`422` on `position`). Every change of names or position is sent to the workspace's sockets as a `workspace.member.updated` frame ([realtime](../../../realtime/README.md#member-updates)).

## Member pictures

`PUT /members/me/picture` sets the caller's profile picture in the session workspace, and `PUT /members/{user_id}/picture` a member's, for workspace admins. The body is the image itself, not JSON, whatever its `Content-Type`: a square (sides may differ by 1 pixel) JPEG, PNG, WebP or non-animated GIF, detected from the content, 128 to 2048 pixels, 5 MB at most. Anything else is a `422` with a message on the `picture` field. The picture is re-encoded without its metadata, kept at 512 pixels at most, with `avatar` renditions at 64, 128 and 256 pixels, and its dominant color is computed ([files](../../../files/README.md#profile-pictures)); the previous picture is deleted. Returns the member with their `picture`.

`DELETE` on the same paths removes the picture, even while the workspace does not use pictures; idempotent. `403` to set one while the workspace's `workspace.member_pictures` setting is off; `404` for someone not an active member. A member whose picture an admin sets or removes is notified (`member.picture_set`, `member.picture_removed`, [memberpictures](../../../memberpictures/README.md#notifications)).

Every member output carries `picture`: `{id, color}`, `null` without one or while the workspace does not use pictures. `id` is a file: `GET /files/{id}/content` or `GET /files/{id}/variants/avatar/{64|128|256}`, readable by the workspace's members and cached for good by browsers (it never changes: a new picture is a new file). `color` (`#rrggbb`) is shown while it loads. A change is sent to the workspace's sockets as `workspace.member.updated` with the picture ([realtime](../../../realtime/README.md#member-updates)).

## Custom emoji

`GET /emoji` lists the [custom emoji](../../../customemoji/README.md) of the session workspace, by shortcode, deleted ones left out: `{list: [{id, shortcode, file, created_by, created_at}]}`. `file` is the image: `GET /files/{id}/content`, readable by the workspace's members, 128 pixels at most, cached for good (an emoji never changes). Members write an emoji `:shortcode:`, and react with it as `:shortcode:` on chat messages and comments, like with a Unicode emoji.

`PUT /emoji/{shortcode}` adds one, for workspace admins, or for any member while the workspace's `workspace.custom_emoji_members` setting is on (`403` otherwise). The shortcode is 2 to 32 lowercase letters, digits, `_` or `-`, and not the shortcode of a standard emoji, as the web client names them (`:smile:`; `422` on `shortcode` either way). The body is the image itself, not JSON, whatever its `Content-Type`: a square (sides may differ by 1 pixel) JPEG, PNG, WebP or non-animated GIF, detected from the content, 32 to 512 pixels, 256 KB at most; anything else is a `422` on `emoji`. It is re-encoded without its metadata at 128 pixels at most ([files](../../../files/README.md#custom-emoji)). `409` when the shortcode is used, or was used by a deleted emoji: a shortcode is never used twice. Returns the emoji, `201`.

`DELETE /emoji/{shortcode}` deletes one: workspace admins any, notifying the member who added it (`emoji.deleted`); members their own, while the setting is on (`403` otherwise). `404` for a shortcode no emoji has. Every reaction with it, on chat messages and comments, is removed with it (each one told as usual), its image is deleted, and its shortcode stays retired. An emoji is never renamed nor changed.

Every addition or deletion is sent to the workspace's sockets as a `workspace.emoji` frame ([realtime](../../../realtime/README.md#custom-emoji)).

## DELETE /members/{user_id} — Remove workspace member

Removes a member from the workspace. Requires `x-busypeople-workspace` header. Idempotent.

The removal is soft: the member loses access (their live connections are closed), while their account, their other workspaces and their content stay. Their workspace names and their project and chat memberships are kept, hidden from project and chat member lists, and come back if they are added again.

An **admin cannot be removed**: `409 MemberIsAdmin`, revoke their admin rights first. Since admins cannot revoke their own rights either, a workspace always keeps an admin and nobody removes themselves.

| Field     | Source | Type   | Required | Description            |
|-----------|--------|--------|----------|------------------------|
| `user_id` | path   | `IDV7` | yes      | Identifier of the user |

## DELETE /members/{user_id}/sessions — Sign a member out

Ends the sessions a member opened in the workspace, with the `ended_by_admin` reason, by one of its admins, and answers `{ended}`, how many ended. Their sessions in other workspaces and outside any stay; signing oneself out keeps the caller's current session. Requires `x-busypeople-workspace` header. In one transaction: the sessions end, an [admin log](../../../adminlogs/README.md) entry is written (`update` on `workspace_members`, the workspace as subject, metadata `user`, `sessions` `ended` and `count`), and when a session of another member ended, the `sessions_ended_by_admin` mail is queued, linking to the workspace. The devices get `401 SessionEnded` and their sockets close with `4401`. `404` for someone who is not a member, `409 ManagedByIntegration` for a bot. Instance admins sign a user out everywhere with [`DELETE /users/{user_id}/sessions`](../users/README.md#delete-user_idsessions--sign-a-user-out).

| Field     | Source | Type   | Required | Description            |
|-----------|--------|--------|----------|------------------------|
| `user_id` | path   | `IDV7` | yes      | Identifier of the user |

## Erasure

`DELETE /members/me/data` erases the caller's data from the session workspace (GDPR erasure), `DELETE /admin/{id}/members/{user_id}/data` a member's, for instance admins acting on the member's written request (written to the admin log). The work is done by [erasures](../../../erasures/README.md).

The member's route takes `{"confirm": "<the workspace's slug>"}`, so a mistaken click does nothing (`422 InvalidRequest` otherwise). It runs in `read_only` and `locked` workspaces too: it is what members need to leave with their data. Workspace admins cannot erase a member: they remove one.

`204`: the membership is closed at once (the member's connections are closed, they are gone from every list, and they are no longer the workspace's SaaS owner), the rest is erased in the background within a minute or two, then the workspace's sockets get a `workspace.member_erased` frame. They leave for good: invited again later, they start empty. Their messages and comments become tombstones, what only they could see is deleted, their shared work stays without their name (shown as a former member), and their account and other workspaces stay.

`409 LastAdmin` for the last active admin of a workspace that has other members: name another admin first. A workspace's only member can erase themself. `404` for an unknown workspace or someone who is not a member (instance admins' route).

| Field     | Source | Type     | Required | Description                                         |
|-----------|--------|----------|----------|-----------------------------------------------------|
| `confirm` | body   | `string` | yes      | Member's route: the workspace's slug, to confirm    |
| `id`      | path   | `IDV7`   | yes      | Instance admins' route: identifier of the workspace |
| `user_id` | path   | `IDV7`   | yes      | Instance admins' route: identifier of the member    |

## POST /members/{user_id}/invitation — Resend invitation

Sends again the invitation to choose a password to an active member who never set one. The still valid token is reused, so earlier links keep working. At most once an hour per member (`429 RateLimit`: the message tells from when, in the time zone of who asks, else the workspace's, else UTC, and names it; `data.retry_in` is the seconds to wait). `409 Conflict` if the member already has a password, `404` if they are not an active member. With mailing disabled, no mail is sent and the response carries `activation_link`; otherwise the response is `{}`.

## PUT /admins/{user_id} — Grant workspace admin

Promotes a workspace member to admin. The user must already be a member. Requires `x-busypeople-workspace` header.

| Field     | Source | Type   | Required | Description            |
|-----------|--------|--------|----------|------------------------|
| `user_id` | path   | `IDV7` | yes      | Identifier of the user |

Returns `400 Bad Request` if the user is not a member of the workspace.

## DELETE /admins/{user_id} — Revoke workspace admin

Removes admin privileges from a workspace member. Requires `x-busypeople-workspace` header. Admins cannot revoke their own: `409 SelfAdmin`.

| Field     | Source | Type   | Required | Description            |
|-----------|--------|--------|----------|------------------------|
| `user_id` | path   | `IDV7` | yes      | Identifier of the user |

## PUT /admin/{id}/members/{user_id} — Add member (instance admin)

Instance admin: add a user, by id, as a member of any workspace, with mandatory `first_name` / `last_name` workspace names. Idempotent: for an active member, the names are updated. A removed member is brought back. No invitation is sent: see [Resend invitation](#post-adminidmembersuser_idinvitation--resend-invitation-instance-admin), and [`POST /users`](../users/README.md) to create a user.

| Field        | Source | Type     | Required | Description                                |
|--------------|--------|----------|----------|--------------------------------------------|
| `id`         | path   | `IDV7`   | yes      | Identifier of the workspace                |
| `user_id`    | path   | `IDV7`   | yes      | Identifier of the user                     |
| `first_name` | body   | `string` | yes      | Workspace-scoped first name (1..128 chars) |
| `last_name`  | body   | `string` | yes      | Workspace-scoped last name (1..128 chars)  |

A person whose email address is outside the workspace's [allowed email domains](../../../workspacesettings/README.md#sign-in-settings) is a `422`.

## POST /admin/{id}/members/{user_id}/invitation — Resend invitation (instance admin)

Instance admin: the same as [`POST /members/{user_id}/invitation`](#post-membersuser_idinvitation--resend-invitation), for a member of any workspace, with the same limit of once an hour. Also `404` when there is no such workspace.

## DELETE /admin/{id}/members/{user_id} — Remove member (instance admin)

Instance admin: remove a user from any workspace, admins included (the removal is soft, as for `DELETE /members/{user_id}`).

| Field     | Source | Type   | Required | Description                 |
|-----------|--------|--------|----------|-----------------------------|
| `id`      | path   | `IDV7` | yes      | Identifier of the workspace |
| `user_id` | path   | `IDV7` | yes      | Identifier of the user      |

## PUT /admin/{id}/admins/{user_id} — Grant admin (instance admin)

Instance admin: promote a workspace member to admin. The user must already be a member.

| Field     | Source | Type   | Required | Description                 |
|-----------|--------|--------|----------|-----------------------------|
| `id`      | path   | `IDV7` | yes      | Identifier of the workspace |
| `user_id` | path   | `IDV7` | yes      | Identifier of the user      |

Returns `400 Bad Request` if the user is not a member of the workspace.

## DELETE /admin/{id}/admins/{user_id} — Revoke admin (instance admin)

Instance admin: remove admin privileges from a workspace member.

| Field     | Source | Type   | Required | Description                 |
|-----------|--------|--------|----------|-----------------------------|
| `id`      | path   | `IDV7` | yes      | Identifier of the workspace |
| `user_id` | path   | `IDV7` | yes      | Identifier of the user      |

## Integrations

Integration tokens reach these routes only, with any scope, as the integration's bot (see [Integration scopes](../../route/README.md#integration-scopes)); every other route refuses them (`403 IntegrationScope`). The bot reads its own profile at `/workspaces/members/{user_id}`.

| Method | Path                            | Scope |
|--------|---------------------------------|-------|
| GET    | `/workspaces/members`           | `*`   |
| GET    | `/workspaces/members_batch`     | `*`   |
| GET    | `/workspaces/members/{user_id}` | `*`   |

For an integration's token only, these routes also tell how to write to each member. Like their name and `time_zone`, it needs no scope:

- `effective_locale` is their language, else the workspace's default (`workspace.default_locale`), else `en_US`.
- `effective_time_zone` is the time zone of their profile, else the workspace's (`workspace.time_zone`), else `UTC` ([`Location`](../../../workhours/README.md)). `time_zone` stays the profile's alone.

## Dependencies

| Dependency                                        | Description                                                                       |
|---------------------------------------------------|-----------------------------------------------------------------------------------|
| [`Workspaces`](../../../workspaces/README.md)     | Workspace business logic                                                          |
| [`Users`](../../../users/README.md)               | Finds or creates the accounts added as members                                    |
| [`Auth`](../../../auth/README.md)                 | Signs members out                                                                 |
| [`AdminLogs`](../../../adminlogs/README.md)       | Admin log entries of the members signed out                                       |
| [`Mailing`](../../../mailing/README.md)           | Tells members they were signed out, and whether invitations are mailed            |
| [`Invitations`](../../../invitations/README.md)   | Invites the members without a password                                            |
| [`Groups`](../../../groups/README.md)             | Groups of members                                                                 |
| [`Projects`](../../../projects/README.md)         | Projects count, and the projects found as principals                              |
| [`Chats`](../../../chats/README.md)               | Messages and calls usage, and the chats found as principals                       |
| [`Pictures`](../../../memberpictures/README.md)   | Sets and removes members' profile pictures                                        |
| [`Integrations`](../../../integrations/README.md) | The integrations behind the bot members                                           |
| [`MFA`](../../../mfa/README.md)                   | Whether the admin requiring a second factor has one                               |
| [`SignIn`](../../../signin/README.md)             | The sign-in methods of the login page                                             |
| [`Domains`](../../../domains/README.md)           | The domains the workspace proves it owns                                          |
| [`Connections`](../../../connections/README.md)   | The workspace's identity providers                                                |
| [`rest.Config`](../../README.md)                  | `REST_PUBLIC_URL`, for the bots' logo URLs                                        |
| `db.Handler`                                      | Transactions of adding a member, resending an invitation and signing a member out |
| `*zap.Logger`                                     | Structured logging                                                                |
| [`rest.Server`](../../README.md)                  | HTTP server for route registration                                                |

## fx integration

```go
fx.New(
    workspaces.Module,
    // ...
)
```
