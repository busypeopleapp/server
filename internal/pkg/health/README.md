# health

The health checks of the modules, gathered and run together for the [readiness route](../rest/resources/monitoring/README.md).

## Overview

Each module that depends on something that can fail (a database, a server, a service) registers a check. The checker runs them all and reports each one's status, and the server's: the worst of them.

| Status   | Meaning                                                          |
|----------|------------------------------------------------------------------|
| `green`  | It works                                                         |
| `yellow` | It does not fully work, but the server still serves its requests |
| `red`    | The server cannot serve its requests: it is not ready            |

Each module decides what is red: a check returns red only when the server cannot work without what it checks. Today only the database, and the broker when its outbox fails too, can be red.

## Registering a check

A check is a name and a function returning a `Result` (a status, why in English, and the measures behind it). In the module, `health.Register` adds the check its constructor builds to the fx value group the checker reads:

```go
var Module = fx.Module("db",
	// ...
	health.Register(newHealthCheck),
)

// newHealthCheck registers the database's health check.
func newHealthCheck(d *DB) health.Check {
	return health.Check{Name: "db", Func: d.CheckHealth}
}
```

`health.Green(details)`, `health.Yellow(message, details)` and `health.Red(message, details)` build results. A check must return once its context is done. A module whose check needs no live connection to tell (a disabled feature) returns green, with `enabled: false` in its details.

The checks are only built when something reads them: in the API server, where the readiness route does.

## Running the checks

`Checker.Run` runs every check in parallel, each within the `health.timeout` setting, and returns a `Report`:

- a check that times out or panics is red, and a status that is not one of the three counts as red;
- the report is served again for the `health.cache_ttl` setting, and concurrent callers share one run, so that probes do not run the checks on each request;
- the checks run on a context of their own: a probe that hangs up does not cancel them;
- each check that is not green is logged as a warning, with its message.

## Checks

| Check        | Package                                 | Red when                                       | Yellow when                                                                      |
|--------------|-----------------------------------------|------------------------------------------------|----------------------------------------------------------------------------------|
| `broker`     | [`broker`](../broker/README.md)         | Disconnected and the outbox late or unreadable | Disconnected with a working outbox, or the outbox late or unreadable             |
| `cachestore` | [`cachestore`](../cachestore/README.md) | Never                                          | Offline, slow or not connected                                                   |
| `db`         | [`db`](../db/README.md)                 | The read or write database does not answer     | Slow, pool nearly full, or saturated                                             |
| `gotenberg`  | [`gotenberg`](../gotenberg/README.md)   | Never                                          | The service does not answer or is unhealthy                                      |
| `mailing`    | [`mailing`](../mailing/README.md)       | Never                                          | No mailer, the last SMTP connection failed, mails late or the backlog unreadable |
| `storage`    | [`storage`](../storage/README.md)       | Never                                          | A storage does not answer or has no driver, no default storage, or none at all   |

## Metrics

| Metric                              | Type      | Labels  | Description                                                     |
|-------------------------------------|-----------|---------|-----------------------------------------------------------------|
| `bp_health_checks_status`           | gauge     | `check` | Health of each check when it last ran: 0 green, 1 yellow, 2 red |
| `bp_health_checks_duration_seconds` | histogram | `check` | Time a check takes                                              |

They are set when the checks run, that is when the readiness route is called.

## Settings

The durations and thresholds of the checker and of the modules' checks are instance settings of the `health` category, declared by [healthsettings](healthsettings/README.md). They are read at each run, so a change applies to the next one. Reading the settings is bounded by the last timeout read (2 s until the first reading), and a setting that cannot be read takes its default: the checks still run when the database or the cache fails.

## Dependencies

| Dependency    | Description                                                                    |
|---------------|--------------------------------------------------------------------------------|
| `Settings`    | The timeout and the cache TTL, from [healthsettings](healthsettings/README.md) |
| `[]Check`     | The checks, from the `health_checks` fx value group                            |
| `*zap.Logger` | Checks that are not green                                                      |

## fx integration

```go
fx.New(
	health.Module,         // provides *health.Checker
	healthsettings.Module, // provides the settings to the checker and the checks
	// ...
)
```
