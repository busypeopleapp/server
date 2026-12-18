# initialization

First-run setup of an instance: an interactive wizard for an administrator, a workspace and the required settings, or an unattended run from environment variables.

## Overview

The `initialization` package runs as an fx module on application start, then shuts down the application. `Run` picks one of two modes:

- **Unattended** when `INIT_SETTINGS`, `INIT_STORAGE` or `INIT_ADMIN_EMAIL` is set, or a SaaS manages the instance (the `saas.public_keys` setting is set, even with `saas.enabled` off, see [saas](../saas/README.md)): no one answers prompts there.
- **Interactive** otherwise: the wizard below.

Running it again is safe in both modes: what exists is kept.

## Unattended

`RunUnattended` runs without prompts, for deployments (a Kubernetes job, a container started by a SaaS):

1. `SeedSettings` writes the settings of `INIT_SETTINGS`, a JSON object of instance settings by full key (`category.key`, as the settings API names them), each only while it is unset: one an instance admin changed since is kept. They are written in key order, the switches (keys ending in `enabled`) last, so a switch's validator sees the settings it turns on: `metrics.enabled` with `metrics.server_listen` in the same run. Values are JSON strings, numbers or booleans, in the setting's own type. They go through the settings handler, so its validators, audit log and change messages apply. An unknown key or an invalid value stops the run (`ErrInvalidSettings`).
2. The app domain (`common.common.app_domain`) must then be set (`ErrMissingSetting` otherwise). Insecure mode keeps its default (`false`: HTTPS) unless given.
3. `EnsureStorage`: with `INIT_STORAGE` and no default storage yet, creates that storage and makes it the default, where workspaces store their files. The value is the JSON body of `POST /storages/s3` or `POST /storages/azblob` (`name` and `settings`, see the [storages resource](../rest/resources/storages/README.md)), plus an optional `type`: `s3` (the default) or `azblob`; another type, or an unknown field, stops the run (`ErrInvalidStorage`). The settings are checked against the bucket or container first, so an unreachable one stops the run. A storage of that name left by an interrupted run is made the default. A default storage, even unavailable, is kept.
4. `CreateNotifiedAdmin`: with `INIT_ADMIN_EMAIL` and no instance admin yet, creates one without a password and queues the mail of a recovery link to choose it, in one transaction. Mailing must be enabled, from `INIT_SETTINGS` or before (`ErrMailingDisabled`): the admin could not sign in otherwise. The server sends the mail once it runs; if the link expires first, the admin asks for another one from the sign-in page.

It creates no workspace: a SaaS puts them, or an instance admin creates them.

```sh
INIT_SETTINGS='{
  "saas.public_keys": "<base64 of the 32 bytes public key, see the saas README>",
  "saas.enabled": true,
  "common.common.app_domain": "acme.busypeople.app",
  "mailing.smtp.address": "smtp.example.com",
  "mailing.smtp.port": 587,
  "mailing.smtp.user": "...",
  "mailing.smtp.password": "...",
  "mailing.from.address": "noreply@acme.example",
  "mailing.enabled": true
}' \
INIT_STORAGE='{"name": "files", "settings": {"bucket": "acme", "endpoint": "https://s3.example.com",
  "region": "eu-west-1", "access_key": "...", "secret_key": "...", "use_path_style": true}}' \
INIT_ADMIN_EMAIL=ops@acme.example server init
```

On Azure, the storage is a Blob container, reached with the pod's workload identity:

```sh
INIT_STORAGE='{"type": "azblob", "name": "files",
  "settings": {"account_url": "https://acme.blob.core.windows.net/", "container": "files"}}'
```

## Interactive

The wizard runs three steps in order. Each step returns whether to continue to the next:

| Step                 | File           | Description                                                                  |
|----------------------|----------------|------------------------------------------------------------------------------|
| `CheckAdministrator` | `user.go`      | Checks for an instance admin; prompts for email/password if none exists      |
| `CheckWorkspace`     | `workspace.go` | Checks for a workspace; prompts for a name and assigns admins if none        |
| `CheckSettings`      | `settings.go`  | Checks required settings (`insecure_mode`, `app_domain`); prompts if missing |

If an earlier step finds that data already exists, initialization stops early (the remaining steps are skipped).

## Configuration

| Variable           | Type     | Default | Validation  | Description                                                                                                                                                 |
|--------------------|----------|---------|-------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `INIT_SETTINGS`    | `string` | empty   | JSON object | Instance settings to write while unset, by full key; set, the run is unattended                                                                             |
| `INIT_STORAGE`     | `string` | empty   | JSON object | Unattended: storage to create and make the default while there is none (`POST /storages/s3` or `/azblob` body, optional `type`); set, the run is unattended |
| `INIT_ADMIN_EMAIL` | `string` | empty   | email       | Unattended: instance admin to create without a password, mailed a recovery link; set, the run is unattended                                                 |

## Dependencies

| Dependency                              | Description                                 |
|-----------------------------------------|---------------------------------------------|
| [`Auth`](../auth/README.md)             | One-time token of the admin's recovery link |
| [`db.Handler`](../db/README.md)         | Database access (read/write pools)          |
| [`Mailing`](../mailing/README.md)       | Queues the admin's recovery mail            |
| [`Settings`](../settings/README.md)     | Application settings management             |
| [`Storage`](../storage/README.md)       | Creates the default storage                 |
| [`Users`](../users/README.md)           | Reads the admin created                     |
| [`Workspaces`](../workspaces/README.md) | Workspace creation                          |
| `fx.Shutdowner`                         | Shuts down the app after completion         |
| `*zap.Logger`                           | Structured logging                          |

## fx integration

```go
fx.New(
    initialization.Module,
    // ...
)
```

The module registers an `OnStart` hook that runs the initialization steps, then calls `Shutdown()`. It is intended to be used by the `init` command, not the main server. In that mode, `cmd/server` replaces the logger with a no-op one: the logs would bury the wizard's questions on the terminal. An error still stops the wizard and is printed.
