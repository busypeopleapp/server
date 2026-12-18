---
name: fx-modules
description: Dependency injection and package wiring in this Go server with uber/fx. Covers consumer-side interfaces in dependencies.go, pure positional New constructors that return concrete types, fx.Module naming, bridging with fx.Annotate and fx.From, registerHooks and newWithHooks lifecycle glue, and ComponentLogger names. Use when creating a package or service, adding or changing a dependency between packages, editing a module.go or dependencies.go, or touching cmd/server/app.
---

# fx modules and dependencies

## Accept interfaces, return concrete types

Interfaces are defined **where they are consumed**, never next to their implementation. A package that depends on another service declares its own minimal interface, listing only the methods it actually calls, in `dependencies.go`. Constructors **return concrete types** (`*Instance`, or `*I` for auth). Consumer-side interfaces must be **exported**, because external `_test` packages use their generated mocks.

Exceptions that stay as interfaces in their own package (do NOT redeclare them per consumer):
- Infrastructure with very wide fan-out: `db.Handler`/`db.Driver`/`db.Querier`, `cachestore.Storer`, `i18n.Locale` (and its embedded-FS interfaces).
- Behavior-rich domain entities returned across packages: `users.User`, `workspaces.Workspace`, `projects.Project`. Pure-data entities (`plans.Plan`, `storage.Storage`, `adminlogs.AdminLog`, `projects.Task`, `projects.Activity`) are concrete structs built from their repository row.
- Internal polymorphic contracts: `storage/storer.Driver`, `broker.Driver`/`Sender`/`Incoming`.
- The cross-package method-parameter interface `users.AuthHandler` (it breaks an import cycle), and the `broker/messages.Message` sum type.

## Modules

Every package exposes `var Module = fx.Module(...)`, with the doc comment `// Module is the fx module for the <name>.`. All modules are composed in `cmd/server/app` (`coreModules` for every mode, `serverModules` for the API server, `initModules` for init; each list sorted). A module that depends on a server-only one is a server module itself; `TestModes` there validates the graph of every mode.

Module names:
- `internal/pkg/<name>/` → the package name (`"initialization"`, `"cachestore"`, `"rest"`).
- `internal/pkg/rest/middlewares/<name>/` → `"middlewares/<name>"` (`"middlewares/cors"`).
- `internal/pkg/rest/resources/<name>/` → `"rest/routes/<name>"` (`"rest/routes/users"`).

`log.ComponentLogger(logger, parts...)` must match the module name: the parts joined by `/` equal it. `fx.Module("middlewares/cors")` → `log.ComponentLogger(logger, "middlewares", "cors")`.

## Constructors are pure and positional

`New` takes its dependencies as positional params: the bridged service-interface params **first**, in a fixed order, then infrastructure params (`db.Handler`, `cachestore.Storer`, `*zap.Logger`, config values). It builds the struct and returns the concrete type. `New` must be safe to call directly in tests: no env or config parsing, no lifecycle registration, no panics. There is **no** separate `NewInstance`/`NewResources` and **no** `Dependencies` `fx.In` struct.

## Bridging concrete types to consumer interfaces

fx resolves by type, so wire each concrete provider into the consumer's interface param with `fx.Annotate` + `fx.From`, one target per leading service param, in the same order:

```go
var Module = fx.Module("settings",
    fx.Provide(fx.Annotate(
        New, // func(adminLogs AdminLogs, broker Broker, key SensitiveKey, db db.Handler, ...) *Instance
        fx.From(new(*adminlogs.Instance), new(*broker.Instance)),
    )),
    fx.Invoke(func(*Instance) {}), // liveness guard
)
```

A module with no service-interface deps uses plain `fx.Provide(New)`.

`fx.From` cannot annotate a function that takes an `fx.In` struct (hence positional constructors), and it maps targets positionally from index 0, so all bridged params must come before the others.

## Infrastructure exceptions

The wide fan-out interfaces (`db.Handler`, `cachestore.Storer`) are consumed by their own name, so there is no `fx.From` target. `New` still returns the concrete type, and a one-line provider exposes it under the interface:

```go
var Module = fx.Module("db",
    fx.Provide(newConfig),
    fx.Provide(newWithHooks), // func(fx.Lifecycle, Config, *zap.Logger) *DB — calls New, then registerHooks
    fx.Provide(newHandler),   // func(*DB) Handler
)
```

This lets `registerHooks` take the concrete type (it needs unexported fields) while consumers keep resolving the interface.

Infrastructure hooks are registered at construction, not with `fx.Invoke`. fx runs `OnStart` hooks in the order they are appended, and `fx.Invoke`s run in module-listing order (alphabetical in `cmd/server/app`). A service whose `OnStart` uses the database would otherwise start before the connections are open. Calling `registerHooks` from `newWithHooks` appends the hook when the instance is built, and fx always builds a dependency before its dependents, so infrastructure hooks run first.

## Side effects live in fx glue, not in `New`

- Env/config parsing → `func newConfig() (Config, error) { return config.Parse[Config]("X") }`, added with `fx.Provide(newConfig)`. `New` takes the parsed value.
- Lifecycle hooks → `func registerHooks(lc fx.Lifecycle, i *Instance, ...) { lc.Append(...) }`, wired with `fx.Invoke(registerHooks)`, which doubles as the liveness guard. Anything the hook needs must be a struct field. Infrastructure that other hooks rely on (`db`, `cachestore`) calls `registerHooks` from `newWithHooks` instead.
- Resource routes → `func registerRoutes(r *Resources, server *rest.Server) { ... }`, wired with `fx.Invoke(registerRoutes)`.

Declare these unexported glue functions **after** the exported `New` (declaration order is checked by `make lint`).
