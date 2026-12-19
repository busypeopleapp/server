# resources/monitoring

Health check endpoints for orchestration systems, monitoring platforms, and clients.

## Overview

The `monitoring` resource exposes three endpoints, open to anyone. Two, the liveness and the readiness, are used by load balancers, orchestration platforms (e.g. Kubernetes), and clients to determine service health. Anonymous requests to them are never [rate limited](../../middlewares/ratelimit/README.md): an orchestrator's probes all come from its node's address, and a `429` would take the pods out of service. They are an internal tool: the [OpenAPI spec](../../route/README.md) leaves them out (`route.WithoutSpecs`).

The third tells the version of the server, for the clients: it is in the spec, and the [Go client](../../../../../pkg/api/README.md) checks it when it is created.

## Endpoints

| Method | Path                    | Auth                                                         | Status       | Description                                                          |
|--------|-------------------------|--------------------------------------------------------------|--------------|----------------------------------------------------------------------|
| GET    | `/monitoring/liveness`  | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `204`        | Always succeeds: confirms the process is running                     |
| GET    | `/monitoring/readiness` | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `200`, `503` | Runs the [health checks](../../../health/README.md) and reports them |
| GET    | `/monitoring/version`   | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `200`        | Tells the version of the server                                      |

### Readiness

The readiness runs the health checks the modules registered (database, broker, cache, storages, Gotenberg, mailing) and answers:

- `200` when no check is red: the service can serve requests, even with some checks yellow;
- `503` when at least one is red.

Both carry the health of the service (the worst of its checks) and of each check:

```json
{
  "status": "yellow",
  "checked_at": "2026-12-03T05:00:00Z",
  "checks": {
    "db": { "status": "green", "duration_ms": 3 },
    "mailing": { "status": "yellow", "duration_ms": 5 }
  }
}
```

An instance administrator also gets, for each check, why it is not green (`message`) and its measures (`details`: latencies, pool usage, outbox backlog, each storage's result...). Others only get the statuses: the messages may tell addresses and internal errors.

The checks run at most once every `health.cache_ttl` (an instance setting, 2 s by default), whatever the number of probes (see [health](../../../health/README.md)).

### Version

The version is the server's semantic version, `0.0.0` for a build that is not a release, and its build when it has one:

```json
{ "version": "v1.2.3", "build": "4f2c1e0" }
```

A client of API `v1.3.x` works with a server `v1.3.0` or later in `v1`: the same major version, and every route it knows of. The [Go client](../../../../../pkg/api/README.md) refuses any other.

## Usage

### Dockerfile

```dockerfile
HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD curl -f http://localhost:8080/monitoring/readiness || exit 1
```

### Kubernetes

```yaml
livenessProbe:
  httpGet:
    path: /monitoring/liveness
    port: 8080
  initialDelaySeconds: 5
  periodSeconds: 10

readinessProbe:
  httpGet:
    path: /monitoring/readiness
    port: 8080
  initialDelaySeconds: 5
  periodSeconds: 10
```

## Dependencies

| Dependency                                              | Description                        |
|---------------------------------------------------------|------------------------------------|
| `HealthChecker` → [`health`](../../../health/README.md) | Runs the health checks             |
| `*zap.Logger`                                           | Structured logging                 |
| [`rest.Server`](../../README.md)                        | HTTP server for route registration |

## fx integration

```go
fx.New(
    health.Module,
    monitoring.Module,
    // ...
)
```
