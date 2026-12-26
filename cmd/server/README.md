# server

The main application binary.

## What it does

Bootstraps and runs the Community Server using [Uber fx](https://github.com/uber-go/fx) for dependency injection. Loads all core modules (auth, broker, cache, database, i18n, logging, mailing, settings, workspaces), REST middlewares, and API resources.

## Usage

```bash
# Start the server
go run cmd/server/main.go

# Apply the pending database migrations, embedded in the binary
go run cmd/server/main.go migrate

# Run initialization (first-time setup), interactively
go run cmd/server/main.go init

# ... or unattended, from environment variables (see the initialization package)
INIT_SETTINGS='{"common.common.app_domain": "acme.busypeople.app"}' go run cmd/server/main.go init

# Start the server with the SFU of calls embedded, at /sfu
SFU_EMBEDDED=true go run cmd/server/main.go
```

With `SFU_EMBEDDED=true`, the server also runs the SFU media server of calls, at `/sfu`: for development and a single small instance. In production, or with several API instances, leave it off and run the standalone `cmd/sfu`, registered with `POST /calls/nodes`. See [Running the SFU](../sfu/README.md#running-the-sfu) for both setups and how to scale. Its logs carry `server: sfu`, the rest of the server's `server: rest` ([log](../../internal/pkg/log/README.md#server)).

## Modules

`main` reads the mode and runs it; the fx modules of each mode are in the [`app`](app/app.go) package:

| Mode                | Function          | Modules                                                                                    |
|---------------------|-------------------|--------------------------------------------------------------------------------------------|
| API server (no arg) | `app.Server(sfu)` | the logger, `coreModules`, `serverModules`, and the embedded SFU when `sfu`                |
| `init`              | `app.Init()`      | the logger, `coreModules`, `initModules`                                                   |
| `migrate`           | `migrate.Up`      | none: it only needs `DB_WRITE_DSN` (see [`migrate`](../../internal/pkg/migrate/README.md)) |

`coreModules` holds the infrastructure and the domains every mode builds on; `serverModules` the domains whose background jobs only the server runs, those that depend on them, the middlewares and the resources. Keep each list sorted.

`TestModes` validates the dependency graph of every mode with `fx.ValidateApp`, without running any constructor, so `make test` catches a module that misses a dependency in one mode: a core module depending on a server one, for example.

## Building

```bash
make build
```

Produces platform-specific binaries in `dist/` with embedded version and build metadata.
