# resources/settings

REST endpoints for managing application settings.

## Overview

The `settings` resource exposes endpoints to list, inspect, and update typed application settings.

## Endpoints

| Method | Path                   | Auth                                                             | Status | Description                         |
|--------|------------------------|------------------------------------------------------------------|--------|-------------------------------------|
| GET    | `/settings`            | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`  | List settings with optional filters |
| GET    | `/settings/categories` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`  | List setting categories             |
| GET    | `/settings/public`     | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)     | `200`  | List public settings                |
| GET    | `/settings/{key}`      | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`  | Get a single setting by key         |
| PATCH  | `/settings/{key}`      | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`  | Update a setting value by key       |

## GET / — List settings

Returns a paginated list of settings. Supports optional filters.

| Parameter       | Source | Type       | Description                                                    |
|-----------------|--------|------------|----------------------------------------------------------------|
| `categories`    | query  | `[]string` | Filter by category keys                                        |
| `search`        | query  | `string`   | Filter settings containing string in key, title or description |
| `only_modified` | query  | `bool`     | Only return modified settings                                  |
| `Range`         | header | `string`   | Pagination range (e.g. `items=0-9`)                            |

## Setting fields

Besides its key, type, value and default, a setting gives what clients need to help editing it: its translated `title`, `description` and `warning`, and, when registered ([settings](../../../settings/README.md)), its bounds `min` and `max` and the only `values` it takes (`value` and translated `label`), all in the string form of `value` (a duration in nanoseconds). A CLI completes and checks a value with them; the web offers a picker.

## GET /categories — List categories

Returns all registered setting categories.

### Category

| Field         | Type     | Description            |
|---------------|----------|------------------------|
| `key`         | `string` | Unique key             |
| `title`       | `string` | Short translated title |
| `description` | `string` | Translated description |

## GET /public — List public settings

Returns a list of public settings. Sensitive values are masked. Does not require any authentication.

It also returns `realtime_enabled`: whether live updates run on the instance (the [realtime](../../../realtime/README.md) socket needs the cache store). Clients read it at start, to tell an instance without live updates, where they poll and save documents as whole versions, from a socket that dropped for a while.

And `mailing_enabled`: whether the instance sends emails ([mailing](../../../mailing/README.md)). Without them, clients leave out the email preferences (notification and chat emails); the notification ones answer `501 NoMailing`.

And `pdf_enabled`: whether documents can be exported as PDF, that is a Gotenberg service is configured (the `gotenberg.url` instance setting) ([gotenberg](../../../gotenberg/README.md)). Without it, clients leave PDF out of the export formats; a PDF export answers `501 NoPDF`.

And `app_min_versions`: the oldest version (`major.minor.patch`) the instance takes of each app kind that has a minimum, such as `{"desktop": "1.2.0"}`; the kinds without one are left out, so it is `{}` when none has ([appversions](../../../appversions/README.md): the higher of the code's floor and the `apps.<kind>_min_version` setting). An app older than its minimum is answered `426 AppUpdateRequired` everywhere but here, `GET /monitoring/version` and `DELETE /sessions` ([appversion middleware](../../middlewares/appversion/README.md)), so it can read this to tell its user to update it.

## GET /{key} — Get setting

Returns a single setting by its key. Sensitive values are masked unless `sensitive=true` is passed.

| Parameter   | Source | Type     | Description            |
|-------------|--------|----------|------------------------|
| `key`       | path   | `string` | Setting key            |
| `sensitive` | query  | `bool`   | Reveal sensitive value |

## PATCH /{key} — Update setting

Updates a setting value. The value is parsed according to the setting's registered type.

| Parameter | Source | Type     | Description         |
|-----------|--------|----------|---------------------|
| `key`     | path   | `string` | Setting key         |
| `value`   | body   | `string` | New value as string |

A value out of `min` and `max`, or none of `values`, is a `422 InvalidRequest` whose detail names the bounds or the values.

Turning on `auth.mfa_required_for_instance_admins` while the admin making the change has no second factor is a `422 MfaNotSetUp`: they would lock themselves out of the admin routes.

## Response body

### Settings list (GET /)

| Field               | Type              | Description                                              |
|---------------------|-------------------|----------------------------------------------------------|
| `list`              | `[]Setting`       | Paginated list of settings                               |
| `count_by_category` | `[]CategoryCount` | Total matching settings per category (before pagination) |

#### CategoryCount

| Field   | Type     | Description        |
|---------|----------|--------------------|
| `key`   | `string` | Category key       |
| `count` | `int64`  | Number of settings |

### Setting (GET /, GET /{key}, PATCH /{key})

| Field         | Type     | Description                                                                |
|---------------|----------|----------------------------------------------------------------------------|
| `key`         | `string` | Unique key of the setting                                                  |
| `type`        | `string` | Setting value type                                                         |
| `default`     | `string` | Default value                                                              |
| `title`       | `string` | Short translated title                                                     |
| `description` | `string` | Translated description                                                     |
| `warning`     | `string` | Translated warning message (omitted when empty)                            |
| `public`      | `bool`   | Whether the setting is publicly readable                                   |
| `sensitive`   | `bool`   | Whether the setting is sensitive                                           |
| `multiline`   | `bool`   | Whether to edit the value in a multi-line field (omitted when false)       |
| `value`       | `string` | Current value (masked with `**************` if sensitive and not revealed) |
| `last_edited` | `time`   | When the setting was last edited (omitted when null)                       |

### Public setting (GET /public)

| Field   | Type     | Description               |
|---------|----------|---------------------------|
| `key`   | `string` | Unique key of the setting |
| `type`  | `string` | Setting value type        |
| `value` | `string` | Current value             |

## Dependencies

| Dependency                                                    | Description                           |
|---------------------------------------------------------------|---------------------------------------|
| [`settings.Handler`](../../../settings/README.md)             | Settings storage and lookup           |
| `Feature` ([realtime](../../../realtime/README.md))           | Whether live updates run              |
| `Service` ([mailing](../../../mailing/README.md))             | Whether the instance sends emails     |
| `Service` ([gotenberg](../../../gotenberg/README.md))         | Whether PDF exports are available     |
| `AppVersions` ([appversions](../../../appversions/README.md)) | The minimum app versions in force     |
| [`MFA`](../../../mfa/README.md)                               | Whether the admin has a second factor |
| `*zap.Logger`                                                 | Structured logging                    |
| [`rest.Server`](../../README.md)                              | HTTP server for route registration    |

## fx integration

```go
fx.New(
    settings.Module,
    // ...
)
```
