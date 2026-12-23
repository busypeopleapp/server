# resources/storages

REST endpoints for storage management.

## Overview

The `storages` resource exposes endpoints for listing, creating, reading, updating, deleting and promoting-to-default storage backends. Three driver flavours are supported today: `local` (filesystem), `s3` (S3 / S3-compatible object stores) and `azblob` (an [Azure Blob Storage](../../../storage/README.md#azure-blob) container). All endpoints require an authenticated instance administrator.

Settings shown in responses have driver secrets stripped (the S3 `secret_key`, the Azure Blob `account_key`), except on `GET /{id}?sensitive=true`, where an instance admin reads them in clear, like instance settings.

## Endpoints

| Method | Path                     | Auth                                                             | Status    | Description                             |
|--------|--------------------------|------------------------------------------------------------------|-----------|-----------------------------------------|
| GET    | `/storages`              | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200/206` | List/search storages                    |
| GET    | `/storages/{id}`         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Get storage by ID                       |
| POST   | `/storages/local`        | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `201`     | Create a local-filesystem storage       |
| POST   | `/storages/s3`           | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `201`     | Create an S3 / S3-compatible storage    |
| POST   | `/storages/azblob`       | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `201`     | Create an Azure Blob storage            |
| POST   | `/storages/validate`     | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `204`     | Validate driver settings (no persist)   |
| PATCH  | `/storages/{id}`         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Update a storage (name and/or settings) |
| PUT    | `/storages/{id}/default` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `204`     | Promote a storage to instance default   |
| DELETE | `/storages/{id}`         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `204`     | Delete a storage                        |

## GET / — List storages

Returns a paginated list of storages with optional `name` and `type` filters.

| Field        | Source | Type     | Required | Description                                                |
|--------------|--------|----------|----------|------------------------------------------------------------|
| `name`       | query  | `string` | no       | Partial match on storage name (case-insensitive)           |
| `type`       | query  | `string` | no       | Restrict to a single driver: `local`, `s3` or `azblob`     |
| `order`      | query  | `string` | no       | Sort field: `updated` (default, most recent first), `name` |
| `order_desc` | query  | `bool`   | no       | Reverse sort order                                         |

Supports pagination via the `Range` header.

## GET /{id} — Get storage by ID

Retrieves a storage by its unique identifier. The S3 `secret_key` and the Azure Blob `account_key` are redacted from the response, unless `sensitive` is true: `settings` then holds the secrets in clear (for a "code" view an admin can copy or download, secrets included).

| Field       | Source | Type   | Required | Description                                                               |
|-------------|--------|--------|----------|---------------------------------------------------------------------------|
| `id`        | path   | `IDV7` | yes      | Identifier of the storage                                                 |
| `sensitive` | query  | `bool` | no       | Reveal sensitive values: the settings' secrets in clear (default `false`) |

Returns `404 Not Found` if the storage does not exist.

## POST /local — Create a local storage

Creates a new local-filesystem storage. The first storage ever created is automatically promoted to the instance default.

| Field                | Source | Type          | Required | Description                                    |
|----------------------|--------|---------------|----------|------------------------------------------------|
| `name`               | body   | `string`      | yes      | Storage display name (1-128 chars, unique)     |
| `settings.root_path` | body   | `string`      | yes      | Absolute on-disk path used as the storage root |
| `settings.file_mode` | body   | `os.FileMode` | no       | Mode for stored files (default `0o600`)        |

Returns `409 Conflict` if a storage with the same name already exists.

## POST /s3 — Create an S3 storage

Creates a new S3 (or S3-compatible, e.g. MinIO) storage. The first storage ever created is automatically promoted to the instance default. Settings are validated by performing a probe `Put` + `Delete` against the bucket at creation time, so credential or permission failures surface here, not at first use.

| Field                     | Source | Type     | Required | Description                                                              |
|---------------------------|--------|----------|----------|--------------------------------------------------------------------------|
| `name`                    | body   | `string` | yes      | Storage display name (1-128 chars, unique)                               |
| `settings.bucket`         | body   | `string` | yes      | S3 bucket name                                                           |
| `settings.endpoint`       | body   | `string` | yes      | S3 endpoint URL                                                          |
| `settings.region`         | body   | `string` | no       | AWS region (default `us-east-1` for non-AWS providers like MinIO)        |
| `settings.access_key`     | body   | `string` | yes      | Access key ID                                                            |
| `settings.secret_key`     | body   | `string` | yes      | Secret access key                                                        |
| `settings.use_path_style` | body   | `bool`   | no       | Use path-style addressing instead of virtual-hosted (required for MinIO) |

Returns `409 Conflict` if a storage with the same name already exists.

## POST /azblob — Create an Azure Blob storage

Creates a new storage on a container of an Azure Blob Storage account. The first storage ever created is automatically promoted to the instance default. The settings are validated with a probe `Put` + `Delete` in the container, so a wrong account, container or role surfaces here. It authenticates with Entra ID (workload identity), or with `account_key` for Azurite (see [storage](../../../storage/README.md#azure-blob)).

| Field                  | Source | Type     | Required | Description                                                             |
|------------------------|--------|----------|----------|-------------------------------------------------------------------------|
| `name`                 | body   | `string` | yes      | Storage display name (1-128 chars, unique)                              |
| `settings.account_url` | body   | `string` | yes      | The account's blob endpoint, `https://<account>.blob.core.windows.net/` |
| `settings.container`   | body   | `string` | yes      | An existing container                                                   |
| `settings.account_key` | body   | `string` | no       | The account's shared key, for Azurite only (an `http` URL requires it)  |

Returns `409 Conflict` if a storage with the same name already exists.

## POST /validate — Validate driver settings

Runs the same validation Create / Update does — JSON parsing, the driver's settings parser, and the live startup probe (S3 or Azure Blob PUT/DELETE round-trip; local Put/Delete in the configured root) — but persists nothing. Used by the admin UI's "Validate settings" button to pre-flight a form before submitting.

| Field      | Source | Type     | Required | Description                                     |
|------------|--------|----------|----------|-------------------------------------------------|
| `type`     | body   | `string` | yes      | Storage driver type (`local`, `s3` or `azblob`) |
| `settings` | body   | `JSON`   | yes      | Driver-specific settings to validate            |

`settings` may be sent either as a JSON object (`{"root_path":"/x"}`) or as a JSON-encoded string (`"{\"root_path\":\"/x\"}"`). The latter is a quirk of admin-UI forms that build the payload from a single text field; the server unwraps it once before validation. The same leniency applies to `PATCH /storages/{id}`'s `settings` field.

Returns `204 No Content` on success and `422 Unprocessable Entity` with the driver's own error message when the settings are rejected (e.g. `"invalid configuration: bucket is required"`, `"invalid configuration: startup check: ..."`).

## PATCH /{id} — Update a storage

Partially updates a storage. The driver `type` is immutable: a storage stays `local`, `s3` or `azblob` for life. When `settings` is provided, the new payload is re-validated against the existing type before being persisted (and the in-memory driver is rebuilt on success). Because settings are stored as opaque JSON, partial updates of settings are not supported — callers must include every field they want to keep.

| Field      | Source | Type     | Required | Description                                                |
|------------|--------|----------|----------|------------------------------------------------------------|
| `id`       | path   | `IDV7`   | yes      | Identifier of the storage                                  |
| `name`     | body   | `string` | no       | Storage display name (1-128 chars)                         |
| `settings` | body   | `JSON`   | no       | Driver-specific settings (must match the storage's `type`) |

Returns `404 Not Found` if the storage does not exist; `409 Conflict` if a storage with the same name already exists.

## PUT /{id}/default — Set storage as default

Promotes the given storage to the instance default. The previous default, if any, is atomically demoted in the same database transaction so the "exactly one default" invariant is never broken.

| Field | Source | Type   | Required | Description               |
|-------|--------|--------|----------|---------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the storage |

Returns `404 Not Found` if the storage does not exist.

## DELETE /{id} — Delete a storage

Deletes a storage by its identifier. Returns `409 Conflict`, with the reason in `details`, when workspaces (deleted ones not purged yet included) or files are still on it.

| Field | Source | Type   | Required | Description               |
|-------|--------|--------|----------|---------------------------|
| `id`  | path   | `IDV7` | yes      | Identifier of the storage |

## Dependencies

| Dependency                                      | Description                        |
|-------------------------------------------------|------------------------------------|
| [`storage.Handler`](../../../storage/README.md) | Storage row + driver lifecycle     |
| `*zap.Logger`                                   | Structured logging                 |
| [`rest.Server`](../../README.md)                | HTTP server for route registration |

## fx integration

```go
fx.New(
    storages.Module,
    // ...
)
```
