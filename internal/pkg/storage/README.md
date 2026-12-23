# storage

Domain package for user-uploaded content (documents, pictures, videos, ...).

## Overview

The `storage` package owns the lifecycle of *configured* storage backends — the rows in the `storages` table — and keeps a live driver instance for each in memory. Drivers (local filesystem, S3, Azure Blob) are validated on every Create/Update and re-built on every mutation through [`storer.New`](storer/), so a row that survives a write is guaranteed to be a working driver. Validation is also exposed standalone via `ValidateSettings`, which both Create and Update call internally and which the admin UI uses for a "test these settings" pre-flight that touches neither the database nor the driver registry.

Driver construction includes a live startup probe — Local writes and deletes a `.busypeople-startup-check-*` file in the configured root; S3 and Azure Blob do the same against the configured bucket or container — so credential, mount and permission problems surface at construction time rather than on the first real I/O call.

Exactly one storage may be marked `is_default = true` at any time; this invariant is enforced by a partial unique index on the table and preserved by `SetDefault` via a two-step transaction. The first storage ever inserted is auto-promoted to default by the `InsertStorage` SQL (no separate API call needed).

## Azure Blob

The `azblob` driver stores files in one private container of an Azure Blob Storage account, under the same keys as the S3 driver. It authenticates with Entra ID through `azidentity`'s default credential (workload identity on AKS, `az login` on a workstation): the identity needs **Storage Blob Data Contributor** on the account or the container. No SAS and no public blob: the server proxies every file. `account_key`, the account's shared key, is only for local development against [Azurite](https://learn.microsoft.com/en-us/azure/storage/common/storage-use-azurite); an `http` `account_url` is refused without it, so a token never goes over plain HTTP.

| Setting       | Required | Description                                                                                                                  |
|---------------|----------|------------------------------------------------------------------------------------------------------------------------------|
| `account_url` | yes      | The account's blob endpoint: `https://<account>.blob.core.windows.net/` (Azurite: `http://127.0.0.1:10000/devstoreaccount1`) |
| `container`   | yes      | An existing container                                                                                                        |
| `account_key` | no       | Shared key, Azurite only; a secret, redacted in outputs as the S3 `secret_key` is                                            |

`Put` streams the content as a block blob, in blocks of 4 MiB, two at a time: an upload holds 8 MiB of memory at most, and a blob can reach about 195 GiB (Azure's 50,000 blocks). A missing blob is not an error for `Delete`, and `Exists` reads only its properties.

## Handler Interface

| Method             | Description                                                                                                                    |
|--------------------|--------------------------------------------------------------------------------------------------------------------------------|
| `CreateLocal`      | Creates a new local-filesystem storage; first-ever storage is promoted to default and goes to the workspaces waiting for one   |
| `CreateS3`         | Creates a new S3 / S3-compatible storage; first-ever storage is promoted to default and goes to the workspaces waiting for one |
| `CreateAzureBlob`  | Creates a new Azure Blob Storage storage; first-ever storage is promoted to default and goes to the workspaces waiting for one |
| `DefaultDriver`    | Returns the instance-default storage and its live driver                                                                       |
| `Delete`           | Deletes a storage by ID; `ErrStorageInUse` when workspaces or files are on it                                                  |
| `Driver`           | Returns the live driver for a storage ID                                                                                       |
| `Get`              | Retrieves a storage by ID                                                                                                      |
| `List`             | Paginated list with optional name (ILIKE) and type filters; sortable by `name` or `updated`                                    |
| `SetDefault`       | Atomically promotes the given storage to default, demoting any previous default; workspaces waiting for a storage get it       |
| `Update`           | Partially updates `name` and/or driver `settings`. Storage type is immutable.                                                  |
| `ValidateSettings` | Runs the same validation Create / Update do, but persists nothing. Used by the admin UI's "Validate settings" pre-flight.      |

## Storage entity

`Storage` is a read-only view of a row in the `storages` table:

| Method      | Returns                                              |
|-------------|------------------------------------------------------|
| `ID`        | `types.IDV7`                                         |
| `Name`      | `string`                                             |
| `Type`      | `repository.StorageType` (`local` / `s3` / `azblob`) |
| `IsDefault` | `bool`                                               |
| `Settings`  | `[]byte` (raw JSON, driver-specific)                 |
| `UsedBytes` | `int64`                                              |
| `CreatedAt` | `time.Time`                                          |
| `UpdatedAt` | `time.Time`                                          |

Driver *implementations* live in the `storer` sub-package. The handler owns their lifecycle and hands them out by identifier through `Driver` / `DefaultDriver`, which is how [`files`](../files/README.md) reaches the backends to read and write content.

## Errors

| Error                   | Condition                                           |
|-------------------------|-----------------------------------------------------|
| `ErrNoSuchStorage`      | Storage not found by ID                             |
| `ErrNameAlreadyUsed`    | Unique name constraint violated on Create or Update |
| `ErrNoDefaultStorage`   | No storage has been configured yet                  |
| `ErrStorageUnavailable` | The row exists but its driver failed to come up     |

Driver-validation failures from `storer.New*` are wrapped with `"invalid configuration: ..."` and surfaced from `CreateLocal` / `CreateS3` / `CreateAzureBlob` / `Update`.

## Default-storage invariant

The `storages_single_default_unique` partial index forbids two `is_default = true` rows. Switching the default therefore requires:

1. `ClearDefaultStorage` — flips the current default off.
2. `SetDefaultStorage` — flips the new default on (and reports rows-affected, so callers can detect a missing id).

`SetDefault` runs both inside a single transaction; failure of either step rolls everything back, leaving the prior default intact. Initial provisioning is handled by `InsertStorage`, which sets `is_default = NOT EXISTS (SELECT 1 FROM storages)` in a single statement — meaning the bootstrap insert is always the default and no separate "promote first storage" call is needed.

## Sub-packages

- [`storer`](storer/) — driver abstraction (`Driver`) and its concrete implementations (`Local`, `S3`, `AzureBlob`). The `storage` package owns rows; `storer` owns I/O.

## Metrics

Declared in [storer/metrics.go](storer/metrics.go) (`bp_storage_ops_...`): the drivers the storage instance hands out are wrapped by `storer.Instrument`, which measures every operation.

| Metric             | Type      | Labels                    | Description                                                                                                                                                                 |
|--------------------|-----------|---------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `total`            | counter   | `backend`, `op`, `result` | Operations on storage backends: `backend` is the storage type (`s3`, `azblob`, `local`), `op` is `put`, `get`, `delete` or `exists`, `result` is `ok` or `error`            |
| `duration_seconds` | histogram | `backend`, `op`           | Time an operation takes: a `put` lasts as long as its body is read, a `get` is the time to open the object                                                                  |
| `used_bytes`       | gaugefunc |                           | Bytes the files stored on all the storages take, as the storages count them, read from the database once a second at most; the same on every instance, read it with `max()` |

## Dependencies

| Dependency                                     | Description                                                 |
|------------------------------------------------|-------------------------------------------------------------|
| [`cachestore.Storer`](../cachestore/README.md) | Redis cache layer (reserved for future per-storage caches)  |
| [`db.Handler`](../db/README.md)                | Database access                                             |
| `*zap.Logger`                                  | Structured logging                                          |
| [`plans.Handler`](../plans/README.md)          | Per-workspace storage / document / message accounting       |
| [`Workspaces`](../workspaces/README.md)        | Gives the default storage to the workspaces waiting for one |

## Health check

`CheckHealth`, registered as the `storage` check of the [readiness](../health/README.md), probes every storage, the default one or not, in parallel: each must have a live driver that answers an `Exists` on `.busypeople-health-check`. Its result is kept `health.storage.cache_ttl`, a [health setting](../health/healthsettings/README.md) of 30 s by default, so that probes do not cost object storage requests each time. A storage that fails leaves its files unreachable but the server still serves the rest, so the check is never red:

| Status   | When                                                                                                          |
|----------|---------------------------------------------------------------------------------------------------------------|
| `green`  | Every storage answers, and one is the default                                                                 |
| `yellow` | A storage has no live driver or does not answer, none is the default, there is none, or they cannot be listed |

The details hold each storage's result, by name.

## fx integration

```go
fx.New(
    storage.Module,
    // ...
)
```

The module registers an `OnStart` hook that calls `refreshList` to instantiate every persisted storage's driver. A driver that fails to come up is logged but does not abort startup — the row is left in place but is not served until the configuration is fixed. Such a row is absent from the driver map, so `Driver` reports `ErrStorageUnavailable` rather than handing back a nil driver.
