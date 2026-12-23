# resources/plans

REST endpoints for plan management.

## Overview

The `plans` resource exposes endpoints for listing, creating, reading, updating and deleting plans. Plans define limits on users, storage, messages, projects, documents and people in a call. A `null` limit means unlimited. They also list the features they include and set limits on workspace settings (see [`plans`](../../../plans/README.md)): `GET /plans/features` and `GET /plans/limits` list the ones packages registered.

## Endpoints

| Method | Path              | Auth                                                             | Status    | Description                  |
|--------|-------------------|------------------------------------------------------------------|-----------|------------------------------|
| GET    | `/plans`          | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200/206` | List/search plans            |
| GET    | `/plans/features` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | List plan features           |
| GET    | `/plans/limits`   | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | List plan limits on settings |
| GET    | `/plans/{id}`     | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Get plan by ID               |
| POST   | `/plans`          | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `201`     | Create a plan                |
| PATCH  | `/plans/{id}`     | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Update a local plan          |
| DELETE | `/plans/{id}`     | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `204`     | Delete a local plan          |

## GET / — List plans

Returns a paginated list of plans with optional name filter.

| Field        | Source | Type     | Required | Description                                                |
|--------------|--------|----------|----------|------------------------------------------------------------|
| `name`       | query  | `string` | no       | Partial match on plan name                                 |
| `order`      | query  | `string` | no       | Sort field: `updated` (default, most recent first), `name` |
| `order_desc` | query  | `bool`   | no       | Reverse sort order                                         |

Supports pagination via the `Range` header.

## GET /features — List plan features

Lists the features a plan can include, in registration order: `key`, translated `title` and `description`. A workspace without a plan has them all.

## GET /limits — List plan limits

Lists the limits a plan can set on workspace settings, in the same shape. `call_participants` is left out: it is the plan's own field. A workspace without a plan, or whose plan leaves a limit out, is not limited.

## GET /{id} — Get plan by ID

Retrieves a plan by its unique identifier.

| Field | Source | Type   | Required | Description            |
|-------|--------|--------|----------|------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the plan |

Returns `404 Not Found` if the plan does not exist.

## POST / — Create plan

Creates a new plan with the given name and optional limits.

| Field               | Source | Type               | Required | Description                                                                     |
|---------------------|--------|--------------------|----------|---------------------------------------------------------------------------------|
| `name`              | body   | `string`           | yes      | Plan name (1-256 chars, must be unique)                                         |
| `users`             | body   | `int32`            | no       | Maximum number of users (null = unlimited)                                      |
| `storage`           | body   | `int64`            | no       | Maximum storage in bytes (null = unlimited)                                     |
| `messages`          | body   | `int64`            | no       | Maximum number of messages (null = unlimited)                                   |
| `projects`          | body   | `int32`            | no       | Maximum number of projects (null = unlimited)                                   |
| `documents`         | body   | `int32`            | no       | Maximum number of documents (null = unlimited)                                  |
| `call_participants` | body   | `int32`            | no       | Most people in a call, at least 2 (null = unlimited)                            |
| `call_hours`        | body   | `int32`            | no       | Most hours of calls (voice or video) per calendar month, UTC (null = unlimited) |
| `features`          | body   | `[]string`         | no       | Features the plan includes (a feature left out is not available)                |
| `limits`            | body   | `map[string]int64` | no       | Limits on workspace settings, by key (a key left out is not limited)            |
| `description`       | body   | `string`           | no       | Description of the plan, for instance admins (up to 2000 chars)                 |

Returns `409 Conflict` if a plan with the same name already exists, and `422` with a `features` or `limits` field error for an unknown feature or limit (or a negative limit).

Plans in responses carry `features` (list of keys), `limits` (map of key to value), `description` (null when none) and `workspaces`: how many workspaces the plan is assigned to. `GET /` counts them in its query, `GET /{id}` and `PATCH /{id}` read the count live (the plan itself is cached), and a plan just created has none. `managed` tells whether a SaaS manages the plan (see [the saas resource](../saas/README.md)): `PATCH /{id}` and `DELETE /{id}` refuse those with `403 SaaSManaged`.

## PATCH /{id} — Update plan

Partially updates a plan's properties. Only provided fields are changed. Setting a numeric limit to a negative value removes the limit (sets it to null/unlimited).

| Field               | Source | Type               | Required | Description                                                                                   |
|---------------------|--------|--------------------|----------|-----------------------------------------------------------------------------------------------|
| `id`                | path   | `IDV7`             | yes      | Identifier of the plan                                                                        |
| `name`              | body   | `string`           | no       | Plan name (1-256 chars)                                                                       |
| `users`             | body   | `int32`            | no       | Max users (null = no change, negative = remove limit)                                         |
| `storage`           | body   | `int64`            | no       | Max storage bytes (null = no change, negative = remove limit)                                 |
| `messages`          | body   | `int64`            | no       | Max messages (null = no change, negative = remove limit)                                      |
| `projects`          | body   | `int32`            | no       | Max projects (null = no change, negative = remove limit)                                      |
| `documents`         | body   | `int32`            | no       | Max documents (null = no change, negative = remove limit)                                     |
| `call_participants` | body   | `int32`            | no       | Most people in a call (null = no change, negative = remove limit, 0 and 1 refused)            |
| `call_hours`        | body   | `int32`            | no       | Most hours of calls per calendar month, UTC (null = no change, negative = remove limit)       |
| `features`          | body   | `[]string`         | no       | Features the plan includes, replacing the current ones (null = no change)                     |
| `limits`            | body   | `map[string]int64` | no       | Limits to change by key: a value sets it, null or negative removes it; keys left out are kept |
| `description`       | body   | `string`           | no       | Description of the plan (null = no change, empty = remove it)                                 |

Returns `404 Not Found` if the plan does not exist, `403 SaaSManaged` if the SaaS manages it, and `422` like `POST` for an unknown feature or limit.

## DELETE /{id} — Delete plan

Deletes a plan by its identifier, and takes it off the workspaces that have it: they are left without a plan, with every feature and no limit. Idempotent: an unknown plan is a `204` too. `403 SaaSManaged` if the SaaS manages it.

| Field | Source | Type   | Required | Description            |
|-------|--------|--------|----------|------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the plan |

## Dependencies

| Dependency                                    | Description                         |
|-----------------------------------------------|-------------------------------------|
| [`plans.Handler`](../../../plans/README.md)   | Plan operations                     |
| [`Workspaces`](../../../workspaces/README.md) | Deletes a plan with its assignments |
| `*zap.Logger`                                 | Structured logging                  |
| [`rest.Server`](../../README.md)              | HTTP server for route registration  |

## fx integration

```go
fx.New(
    plans.Module,
    // ...
)
```
