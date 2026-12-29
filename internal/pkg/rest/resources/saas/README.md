# resources/saas

REST endpoints a SaaS calls to manage the plans and workspaces it sells on the instance, put integrations in them, and read their usage. To build your own, start with [Building your own SaaS](../../../saas/README.md#building-your-own-saas).

## Overview

The `saas` resource is the instance's side of the SaaS (see [saas](../../../saas/README.md)). Every route requires a SaaS token, and answers `403 SaaSDisabled` while the `saas.enabled` setting is off (the default) or `saas.public_keys` is empty. Plans and workspaces are named by the SaaS's own identifiers (`external_id`, up to 255 characters), and every write is idempotent: the SaaS sends what it wants, as many times as it needs, for instance after a call timed out.

## Endpoints

| Method | Path                                          | Auth                                                    | Status    | Description                                             |
|--------|-----------------------------------------------|---------------------------------------------------------|-----------|---------------------------------------------------------|
| PUT    | `/saas/plans/{external_id}`                   | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `201/200` | Create or update a managed plan                         |
| DELETE | `/saas/plans/{external_id}`                   | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `204`     | Delete a managed plan                                   |
| PUT    | `/saas/workspaces/{external_id}`              | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `201/200` | Create, update or restore a managed workspace           |
| GET    | `/saas/workspaces/{external_id}`              | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `200`     | Get a managed workspace, deleted or not                 |
| DELETE | `/saas/workspaces/{external_id}`              | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `204`     | Delete a managed workspace                              |
| PUT    | `/saas/workspaces/{external_id}/integrations` | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `201/200` | Add an integration to a managed workspace and set it up |
| POST   | `/saas/workspaces/{external_id}/plan-check`   | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `200`     | What a workspace uses beyond a plan                     |
| GET    | `/saas/slugs/{slug}`                          | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `200`     | Whether a new workspace could take a slug               |
| GET    | `/saas/usage`                                 | [`AuthenticatedSaaS`](../../middlewares/saas/README.md) | `200`     | Usage of the managed workspaces and the instance        |

## PUT /plans/{external_id} — Put a plan

The whole plan, as `POST /plans` takes it (see [plans](../plans/README.md#post---create-plan)): `name` (unique on the instance), `description`, `users`, `storage`, `messages`, `projects`, `documents`, `call_participants`, `call_hours`, `features` and `limits`. A field left out is unlimited or not included, unlike `PATCH /plans/{id}`.

Returns `201` with the plan when it was created, `200` otherwise, `409 Conflict` when another plan has the name or the plan was created at the same time, and `422` for an unknown feature or limit.

## DELETE /plans/{external_id} — Delete a plan

Returns `204`, also for an unknown plan, and `409 Conflict` while workspaces have it.

## PUT /workspaces/{external_id} — Put a workspace

| Field              | Source | Type     | Required | Description                                                                                              |
|--------------------|--------|----------|----------|----------------------------------------------------------------------------------------------------------|
| `external_id`      | path   | `string` | yes      | Identifier of the workspace in the SaaS                                                                  |
| `name`             | body   | `string` | yes      | Workspace name (max 64 chars)                                                                            |
| `slug`             | body   | `string` | yes      | Workspace slug, its address `<slug>.<domain>` (max 128 chars, lowercased; never `admin`, `api` or `www`) |
| `plan`             | body   | `string` | no       | External id of its plan, put first (null = none: unlimited)                                              |
| `state`            | body   | `string` | yes      | `active`, `read_only` or `locked`                                                                        |
| `owner.email`      | body   | `string` | yes      | Email of the owner's account, created when there is none                                                 |
| `owner.first_name` | body   | `string` | yes      | Owner's first name (max 128 chars)                                                                       |
| `owner.last_name`  | body   | `string` | yes      | Owner's last name (max 128 chars)                                                                        |
| `owner.locale`     | body   | `string` | no       | Language of an account created for the owner (default: the instance's); ignored for one that exists      |

Creates the workspace, or brings it to what is sent, restoring it if it was deleted and not purged yet. The owner becomes an admin of it.

Returns `201` when it was created, `200` otherwise, with the workspace (below). Errors:

- `403 PlanQuota` when the plan has no room for the owner;
- `409 Conflict` when the slug is taken, the workspace was deleted longer ago than the purge delay, or it was created at the same time;
- `422` for an invalid slug or owner name, an unknown `owner.locale`, a plan the SaaS did not put, or an owner whose email address is outside the workspace's [allowed email domains](../../../workspacesettings/README.md#sign-in-settings) (field error on `owner`).

The workspace output carries `external_id`, `id`, `name`, `slug`, `url`, `plan` (its external id), `state`, `deleted_at` (null while in use) and `owner`: `id`, `email`, `accepted` (whether the owner chose a password) and, until then, `invitation_link` and `invitation_expires_at`. Redirect the buyer to `invitation_link` to choose their password; a `PUT` after it expires gives a new one.

## GET /workspaces/{external_id} — Get a workspace

Returns the workspace as `PUT` does, deleted or not; `404` when there is none, or it was purged.

## DELETE /workspaces/{external_id} — Delete a workspace

Its members lose it at once; it is purged after the instance's `workspaces.purge_days` delay, and a `PUT` restores it until then. Returns `204`, also for an unknown workspace.

## PUT /workspaces/{external_id}/integrations — Put an integration

Takes `manifest_url` (max 2048 chars), and has that integration in the workspace and set up, without an admin's browser: the instance posts the setup code to the integration's `setup_url` ([how](../../../integrations/README.md#without-a-browser)). The manifest is approved as it is, with the scopes and events it asks for. It can be sent again safely:

| The workspace                 | Status | What happens                                            |
|-------------------------------|--------|---------------------------------------------------------|
| Does not have it              | `201`  | It is added, then set up                                |
| Has it, waiting for its setup | `200`  | It is set up                                            |
| Has it, active                | `200`  | Nothing                                                 |
| Removed it                    | `200`  | Nothing: `state` says `removed`, it is not brought back |

Integrations are turned on in the workspace when nobody ever set its `integrations.enabled` setting. Returns the integration: `id`, `name`, `manifest_url` and `state` (`active`, `setup_pending` or `removed`). Allow the call 45 seconds: the integration has 10 to answer its setup. Errors:

- `403 IntegrationsOff` when they are off; its detail names where: `instance`, `plan`, or `workspace` when one of its admins turned them off;
- `403 PlanQuota` when the workspace has as many as it may;
- `404` when there is no such workspace, or it is deleted;
- `422 ManifestUnreachable` or `InvalidManifest` (its details name the problems);
- `502 IntegrationSetupFailed` when the integration did not confirm its setup; its detail says what it answered. The integration is in the workspace and waits for its setup: send the same call again.

## POST /workspaces/{external_id}/plan-check — Check a plan

Takes `plan`, the external id of a plan put first, and tells what giving it to the workspace would change. Nothing changes.

| Field                   | Type     | Description                                                                                                                    |
|-------------------------|----------|--------------------------------------------------------------------------------------------------------------------------------|
| `excesses[].kind`       | `string` | `quota`, `feature` or `limit`                                                                                                  |
| `excesses[].key`        | `string` | The quota (`users`, `storage`, `messages`, `projects`, `documents`), feature (`sso`, `integrations`) or limit (`integrations`) |
| `excesses[].used`       | `int`    | What the workspace has                                                                                                         |
| `excesses[].allowed`    | `int`    | The most the plan allows, 0 for a feature                                                                                      |
| `settings[].key`        | `string` | A [workspace setting](../../../workspacesettings/README.md) the plan would turn off or lower; its value is kept                |
| `settings[].feature`    | `string` | The feature it needs (null when it has a limit)                                                                                |
| `settings[].limit`      | `string` | The plan's limit that lowers it (null when it needs a feature)                                                                 |
| `settings[].before`     | `string` | Its value now                                                                                                                  |
| `settings[].after`      | `string` | Its value under the plan                                                                                                       |
| `settings[].customized` | `bool`   | Whether the workspace set its value, rather than having the default one                                                        |

The workspace fits the plan when `excesses` is empty. The hours of calls are left out, as they start again each month. Returns `404` when there is no such workspace or it is deleted, and `422` for an unknown plan.

## GET /slugs/{slug} — Check a slug

Returns the `slug` and its `status`:

| Status     | Description                                                                                                         |
|------------|---------------------------------------------------------------------------------------------------------------------|
| `free`     | A new workspace could take it                                                                                       |
| `taken`    | A workspace has it, or a deleted one that waits for its purge                                                       |
| `reserved` | The instance keeps it: `admin`, `api` or `www`                                                                      |
| `invalid`  | Not a slug (see the [slug rules](../../../workspaces/README.md#slug-rules)); checked as sent, so lowercase it first |

A `free` slug is not held: the `PUT` of the workspace can still answer `409`.

## GET /usage — Usage

Returns `month` (the start of the current calendar month, UTC), `workspaces` (each managed workspace in use: `external_id`, `id`, `state`, `plan`, `seats`, `storage_bytes`, `messages`, `projects`, `documents`, `call_seconds`) and `instance` (`storage_bytes`, `users`, `active_users` in the last 30 days, `call_seconds`, and `workspaces` counted by `active`, `read_only`, `locked` and `deleted`). Workspaces are counted as their plan quotas count them.

## Dependencies

| Dependency                        | Description                                   |
|-----------------------------------|-----------------------------------------------|
| [`SaaS`](../../../saas/README.md) | Manages the plans and workspaces, reads usage |
| [`rest.Server`](../../README.md)  | HTTP server for route registration            |

## fx integration

```go
fx.New(
    saasResource.Module,
    // ...
)
```
