# resources/integrations

REST endpoints of the [integrations](../../../integrations/README.md): the admins of the session workspace (`x-busypeople-workspace`) add, approve, set up and remove integrations; an integration's server exchanges its setup code; browsers load the integrations' logos. The token endpoint of the integrations is the workspace's [OAuth token endpoint](../../../oauthserver/README.md) (`grant_type=client_credentials`).

## Endpoints

| Method | Path                                 | Auth                                                                   | Status       | Description                                                                                                               |
|--------|--------------------------------------|------------------------------------------------------------------------|--------------|---------------------------------------------------------------------------------------------------------------------------|
| GET    | `/integrations/scopes`               | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`        | The scopes, with what each allows, translated                                                                             |
| POST   | `/integrations/preview`              | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | Fetch and check a manifest (`manifest_url`), adding nothing; gives its `manifest_digest`                                  |
| GET    | `/integrations`                      | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | The integrations, oldest first, with `count` and `max`; answers while integrations are off (each one `stopped`)           |
| POST   | `/integrations`                      | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `201`        | Add one as previewed (`manifest_url`, `manifest_digest`); gives it and its `setup_redirect`                               |
| GET    | `/integrations/{id}`                 | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | An integration                                                                                                            |
| POST   | `/integrations/{id}/approve`         | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | Approve the update waiting (`manifest_digest`, as shown)                                                                  |
| POST   | `/integrations/{id}/setup`           | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | A new `setup_redirect`, to finish the setup or run it again                                                               |
| POST   | `/integrations/{id}/settings`        | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | A `settings_redirect` to its own settings, to open in a new tab; `409` without a `settings_url` or before its setup       |
| POST   | `/integrations/{id}/secret`          | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | Rotate the secret: the integration stops until set up again, through the `setup_redirect` given                           |
| GET    | `/integrations/{id}/calls`           | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`, `206` | The integration's API calls, newest first, paginated (`Range: items=...`); see [Calls](#calls)                            |
| GET    | `/integrations/{id}/deliveries`      | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`, `206` | The delivery log of its webhook, newest event first, kept 7 days, paginated (`Range: items=...`); see [Webhook](#webhook) |
| POST   | `/integrations/{id}/webhooks/resume` | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`        | Resume its paused webhook: its events waiting are sent again at once; gives the integration                               |
| DELETE | `/integrations/{id}`                 | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`        | Remove it: its secret and tokens stop at once, its bot leaves the workspace                                               |
| POST   | `/integrations/exchange`             | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)           | `200`        | The integration's server trades its setup `code` for its credentials, given once                                          |
| POST   | `/integrations/settings/exchange`    | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)  | `200`        | An integration's token only, without any scope: trades a settings `code` for the admin who opened them                    |
| GET    | `/integrations/{id}/logo`            | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)           | `200`        | An integration's logo, public (an `<img>` sends no credentials); optional `size` 64, 128 or 256                           |

## States

An integration's `state`:

| State             | When                                                                                                               |
|-------------------|--------------------------------------------------------------------------------------------------------------------|
| `stopped`         | A switch is off; `stopped_by` names it: `instance`, `plan` or `workspace`                                          |
| `setup_pending`   | Added, or its secret rotated: it waits for its setup exchange                                                      |
| `webhooks_paused` | Its webhook failed for a day and is paused: its events wait (`webhook`)                                            |
| `update_pending`  | Its manifest asks for more scopes or events: `update` shows them (`added_scopes`, `added_events`) and their digest |
| `active`          | Set up, nothing waiting                                                                                            |

They are checked in this order: `stopped`, `setup_pending`, `webhooks_paused`, `update_pending`, `active`.

`manifest_warning` tells the latest fetch of the manifest failed (`message`, `since`); the integration keeps its manifest meanwhile.

An integration and a preview carry their manifest's listing: `description` and `summary` in the request's locale (else in English), `documentation_url`, `changelog_url`, `terms_url`, `privacy_url`, `license` (an SPDX expression, `null` when not open source), `source_url`, `publisher` (`{name, email, url}`), `support` (`{url, email}`), `categories`, `screenshots` (`{url, caption}`, the caption in the request's locale), `pricing` (`null` when not told) and `data_location` (country codes). An integration added before manifests had to name them may have `publisher` and `support` `null` and no `terms_url` nor `privacy_url`. A new manifest changing its terms, privacy policy, license or publisher notifies the admins (`integration.terms_changed`). The [manifest's rules](../../../integrations/README.md#manifest) are in the integrations README.

## Webhook

`webhook` is `null` for an integration without a `webhook_url` (it will get its events over the WebSocket). Otherwise:

| Field           | Description                                                                                                       |
|-----------------|-------------------------------------------------------------------------------------------------------------------|
| `state`         | `active`, or `paused` after failing for a day, until an admin resumes it or it answers a probe (every 15 minutes) |
| `failing_since` | When its failures began; `null` while it answers                                                                  |
| `paused_at`     | When it was paused; `null` while active                                                                           |
| `pending`       | Deliveries waiting                                                                                                |
| `dropped`       | Deliveries dropped past the workspace's `integrations.webhook_backlog`, over the last 7 days                      |

A delivery of `/integrations/{id}/deliveries` is `{event, type, state, attempts, next_attempt_at, last_attempt_at, last_status, last_error, dropped_reason, delivered_at, created_at}`: `state` is `pending`, `delivered` or `dropped`, `dropped_reason` `backlog`, `expired` (failing for a day), `removed` (with the integration) or `no_webhook` (its manifest no longer names one). A paused webhook notifies the admins (`integration.webhooks_paused`) and changes the integration (`workspace.integration.updated` frame); so does its resuming. The payloads and headers of the webhooks are in the [integrations README](../../../integrations/README.md#webhooks).

## Errors

| Status | Code                  | When                                                                                                 |
|--------|-----------------------|------------------------------------------------------------------------------------------------------|
| `400`  | `BadRequest`          | The setup code is invalid, expired (5 minutes) or already used                                       |
| `403`  | `IntegrationsOff`     | A switch is off; its detail names it (`instance`, `plan`, `workspace`)                               |
| `403`  | `PlanQuota`           | The workspace has as many integrations as it may                                                     |
| `404`  | `NotFound`            | No such integration in the workspace, or it was removed                                              |
| `409`  | `Conflict`            | The workspace already has this manifest URL, no update waits, or the webhook to resume is not paused |
| `409`  | `ManifestChanged`     | The manifest changed since it was shown: preview it again                                            |
| `422`  | `ManifestUnreachable` | The manifest could not be fetched                                                                    |
| `422`  | `InvalidManifest`     | The manifest is invalid; its details list the problems                                               |

## Calls

Each call of the history (kept `integrations.calls_retention_days` days, 30 by default; of the calls refused past the calls per minute, the first of each minute only):

| Field         | Description                                                                              |
|---------------|------------------------------------------------------------------------------------------|
| `id`          | The call's id                                                                            |
| `method`      | HTTP method                                                                              |
| `route`       | The route's template (`/projects/{id}/tasks`), never the path called                     |
| `scope`       | The scope the route declares, `*` for any integration, `null` for a route closed to them |
| `status`      | HTTP status answered                                                                     |
| `outcome`     | `ok`, `denied`, `rate_limited`, `client_error` or `server_error`                         |
| `target`      | What the path named (`type`, `id`): the last identifier, `null` without one              |
| `duration_ms` | Time to answer                                                                           |
| `created_at`  | When it was called                                                                       |

## Setup exchange

The browser comes to the integration's `setup_url` with `code`, `installation`, `api_url` and `return_url`. The integration's server posts `{"code": ...}` to `/integrations/exchange` and gets `installation_id` (its OAuth `client_id`), `client_secret`, `signing_secret`, `token_url`, `api_url`, `workspace_id`, `workspace_slug`, `bot_id`, `scopes` and `events`. It then sends the browser back to `return_url`.

## Settings

An integration whose manifest has a `settings_url` answers it, with `can_open_settings`: whether `POST /integrations/{id}/settings` answers now (set up, integrations on). The browser opens the `settings_redirect`: the `settings_url` with `code`, `installation`, `api_url` and `return_url`. The integration's server posts `{"code": ...}` to `/integrations/settings/exchange` with its access token, and gets:

| Field                 | What                                                                                                       |
|-----------------------|------------------------------------------------------------------------------------------------------------|
| `user_id`             | The admin who opened the settings                                                                          |
| `name`                | Their first and last names, else their nickname, else their email                                          |
| `effective_locale`    | Their language, else the workspace's default, else `en_US`                                                 |
| `effective_time_zone` | Their time zone, else the workspace's, else `UTC`                                                          |
| `return_url`          | The integration's page in the web app: to use rather than the query's `return_url`, which anyone may write |

A code that cannot be exchanged answers `400` (see [the module](../../../integrations/README.md#settings)). `Test_Settings_SDK_SQL` runs a bot of the [Go SDK](../../../../../pkg/integration/README.md) against these routes, on a real database (`BP_TEST_DATABASE_URL`).

## Logos

An integration's `logo_url` is `<REST_PUBLIC_URL>/integrations/<id>/logo?v=<hash>`, the copy the API keeps of its manifest's logo, or `null` without one. The route answers as the [OAuth clients' logos](../oauth/README.md#logos) do: a PNG, cached a day, with an `ETag` (`304` on a matching `If-None-Match`), `nosniff`, a sandboxing CSP and `Cross-Origin-Resource-Policy: cross-origin`.

A preview's `logo` is the image itself, since nothing is stored yet: a `data:image/png;base64,...` URL of a PNG of 128 px at most, so that the admin's browser does not contact the integration's server. It is `null` when the manifest has no logo, or when it could not be fetched within 3 seconds or is not a usable image. The preview's `logo_url` is the manifest's own.

## Dependencies

| Dependency                                        | Description                                                                                |
|---------------------------------------------------|--------------------------------------------------------------------------------------------|
| [`Integrations`](../../../integrations/README.md) | Integrations, setup, logos, call history, webhook deliveries                               |
| [`rest.Config`](../../README.md)                  | `REST_PUBLIC_URL`, for the logos and the API's URL; provides the integrations' `PublicURL` |
| `*zap.Logger`                                     | Structured logging                                                                         |
| [`rest.Server`](../../README.md)                  | HTTP server for route registration                                                         |
