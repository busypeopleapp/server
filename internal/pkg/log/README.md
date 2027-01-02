# log

Structured logging built on [zap](https://pkg.go.dev/go.uber.org/zap), with a custom fx event logger and a helper for component-scoped loggers.

## Overview

The `log` package provides the application's `*zap.Logger` as an fx module. It reads configuration from environment variables, builds a zap logger (development or production), and wires it into the fx dependency graph. Logs go to the standard output, whatever their level: storing them is the job of what runs the server. Only the errors that stop it before or outside the logger (an invalid configuration, a start that fails) go to the standard error. It also replaces the default fx event logger with a custom `ZapLogger` that routes lifecycle events through zap.

## Configuration

| Variable         | Type   | Default | Validation                     | Description                                     |
|------------------|--------|---------|--------------------------------|-------------------------------------------------|
| `LOG_LEVEL`      | string | `info`  | `oneof=debug info warn error`  | Minimum log level                               |
| `LOG_PRODUCTION` | bool   | `false` |                                | Use production config (JSON output, sampling)   |

## ComponentLogger

`ComponentLogger` creates a child logger with a `"component"` field set to the given parts joined by `/`. It is used across all modules to tag log output with the originating module name.

```go
// Single component
logger := log.ComponentLogger(deps.Log, "rest")
// component: "rest"

// Multiple components
logger := log.ComponentLogger(deps.Log, "middlewares", "cors")
// component: "middlewares/cors"

// No components — returns the logger unchanged
logger := log.ComponentLogger(deps.Log)
```

The component value must match the `fx.Module()` name for that package (see AGENTS.md for the naming convention).

## Server

Each log line also carries a `"server"` field (`FieldServer`): which server wrote it, to filter by server whatever the component.

| Value  | Constant     | Logs of                                                                                   |
|--------|--------------|-------------------------------------------------------------------------------------------|
| `rest` | `ServerREST` | The API server (`cmd/server`): the REST server, its background jobs and its other modules |
| `sfu`  | `ServerSFU`  | The SFU: `cmd/sfu`, or the SFU embedded in the API server (`SFU_EMBEDDED`)                |
| `turn` | `ServerTURN` | The TURN server (`cmd/turn`)                                                              |

`Server(name)` is an fx option that decorates `*zap.Logger` with the field for the modules of its scope. `cmd/sfu` and `cmd/turn` put it at the top of their app. `cmd/server` puts its modules in an `fx.Module` with `Server(ServerREST)`, and the embedded SFU (`embedded.Module` and its REST resource) in another with `Server(ServerSFU)`: a constructor gets the logger of the scope it is provided in, so the embedded SFU's lines say `sfu` although it runs in the API server. A logger takes the field once: a scope inside one that sets it must not set it again, or the line would carry it twice.

The fx event logger (`ZapLogger`) and the logger's own first line have no server, nor does `cmd/server init`, whose logs are off.



`New` wraps the logger's core with `CanceledCore`: an entry whose `error` field (or one added with `With`) is a canceled context's error, as when a client leaves before its request ends or the server stops, is written at debug level, without its stack trace, whatever level it was logged at. It is not a fault to look into, and the 665 or so `Warn` calls of the modules need no change. Deadlines exceeded (a route timeout) keep their level: a slow request is worth seeing. With debug off, such entries are dropped.

Modules return `db.Error(cause)` after logging a failed query: for a canceled cause it still matches `context.Canceled`, so logging it again is demoted too. The REST router does the same for a request canceled by its client, whatever error a module returned. `Failure` and `FailureAt` remain for callers that choose the level themselves.

## ZapLogger (fx event logger)

`ZapLogger` implements `fxevent.Logger` and routes all fx lifecycle events through zap:

| Event                | Level   | Message                              |
|----------------------|---------|--------------------------------------|
| `OnStartExecuting`   | `debug` | `OnStart hook executing`             |
| `OnStartExecuted`    | `debug` | `OnStart hook executed`              |
| `OnStartExecuted`    | `warn`  | `OnStart hook failed` (on error)     |
| `OnStopExecuting`    | `debug` | `OnStop hook executing`              |
| `OnStopExecuted`     | `debug` | `OnStop hook executed`               |
| `OnStopExecuted`     | `warn`  | `OnStop hook failed` (on error)      |
| `Supplied`           | `debug` | `supplied`                           |
| `Supplied`           | `warn`  | `error encountered...` (on error)    |
| `Provided`           | `debug` | `provided` (one per output type)     |
| `Replaced`           | `debug` | `replaced`                           |
| `Decorated`          | `debug` | `decorated`                          |
| `Run`                | `debug` | `run`                                |
| `Run`                | `warn`  | `error returned` (on error)          |
| `Invoking`           | `debug` | `invoking`                           |
| `Invoked`            | `warn`  | `invoke failed` (on error only)      |
| `Stopping`           | `debug` | `received signal`                    |
| `Started`            | `debug` | `started`                            |
| `Started`            | `warn`  | `start failed` (on error)            |
| `RollingBack`        | `warn`  | `start failed, rolling back`         |
| `RolledBack`         | `warn`  | (on error only)                      |
| `LoggerInitialized`  | `debug` | `initialized custom fxevent.Logger`  |

## fx integration

```go
fx.New(
    log.Module,
    // other modules...
)
```

The module provides `*zap.Logger` and replaces the fx event logger with `ZapLogger`.
