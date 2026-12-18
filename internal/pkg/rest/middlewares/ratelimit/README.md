# middlewares/ratelimit

HTTP middleware that enforces per-minute request rate limits.

## Overview

The `ratelimit` middleware counts requests in Redis counters ([`cachestore.Storer`](../../../cachestore/README.md)) over fixed one-minute windows. A window starts with its first request: the counter's key expires a minute later, and the requests after it never push that back, so a client asking all the time still gets a fresh count every minute. Each request increments the counter (one atomic script, which also sets the expiry when the key has none: no counter lives forever) and checks it against the limit. Over the limit, the middleware answers `429 Too Many Requests` until the window ends.

Rate limits are applied separately for anonymous and authenticated users:
- **Anonymous** requests are keyed by client IP (from [`remoteaddr`](../remoteaddr/README.md)).
- **Authenticated** requests are keyed by user ID (from [`auth`](../auth/README.md)).

The middleware fails open — if Redis is unavailable, requests pass through without rate limiting.

## Architecture

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
Request
  │
  ├── cfg.Enabled == false ──► pass through
  │
  ├── route disables ratelimit ──► pass through
  │
  └── check rate limit
        │
        ├── Incr(key, 1m) ──► INCRBY; expiry set once, when the key has none
        ├── TTL(key) ──► X-Ratelimit-Reset (the window's end)
        │
        ├── count <= limit ──► set headers ──► pass through
        └── count >  limit ──► set headers + Retry-After ──► 429 Too Many Requests
```

</details>

The cache calls of a check run on a context detached from the request (bounded to 2 seconds): a request the client cancels is still counted.

## Rate limit resolution

Limits are resolved in order of precedence:

| Priority | Source        | Description                                                                                                                                  |
|----------|---------------|----------------------------------------------------------------------------------------------------------------------------------------------|
| 1        | Route options | Per-route overrides via `WithRatelimitAnonymous`, `WithRatelimitAuthenticated`, `WithoutRatelimitAnonymous`, `WithoutRatelimitAuthenticated` |
| 2        | Global config | Default limits from environment variables                                                                                                    |

Per-route options can override the default limit or disable rate limiting entirely for anonymous or authenticated requests independently. The [monitoring](../../resources/monitoring/README.md) probes (`/monitoring/liveness`, `/monitoring/readiness`) are never limited for anonymous requests: an orchestrator's probes all come from its node's address, and a `429` on them would take the pods out of service.

## Cache key strategy

Rate limit counters use cache keys scoped by route:

- Routes **with** specific rate limit overrides get their own bucket: `ratelimit:<type>:<id>:<route-path>`
- Routes **without** overrides share the global bucket: `ratelimit:<type>:<id>:general`

This means routes that don't define custom limits share a single counter per user/IP, preventing accidental per-route isolation that would effectively multiply the global limit.

## Response headers

When rate limiting is active, the following headers are set on every response:

| Header                  | Description                                    |
|-------------------------|------------------------------------------------|
| `X-Ratelimit-Limit`     | Maximum number of requests allowed per window  |
| `X-Ratelimit-Remaining` | Number of requests remaining in current window |
| `X-Ratelimit-Reset`     | Unix timestamp when the current window ends    |

A `429` also carries `Retry-After`, the seconds until the window ends (at least 1). The [CORS](../cors/README.md#default-headers) middleware exposes all four to browsers.

## Configuration

| Env var                        | Type   | Default | Description                                   |
|--------------------------------|--------|---------|-----------------------------------------------|
| `REST_RATELIMIT_ENABLED`       | bool   | `false` | Enable rate limiting                          |
| `REST_RATELIMIT_ANONYMOUS`     | uint32 | `600`   | Default requests per minute for anonymous     |
| `REST_RATELIMIT_AUTHENTICATED` | uint32 | `600`   | Default requests per minute for authenticated |

**Startup check:** When `REST_RATELIMIT_ENABLED=true`, the module verifies at startup that Redis is also enabled (`REDIS_ENABLED=true`). If not, the application fails to start with a clear error message. This prevents silently running with no effective rate limiting.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_rest_ratelimit_...`).

| Metric           | Type    | Labels | Description                                                                      |
|------------------|---------|--------|----------------------------------------------------------------------------------|
| `rejected_total` | counter | `user` | Requests rejected for exceeding their rate limit; `anonymous` or `authenticated` |

## Dependencies

| Dependency                                           | Description                        |
|------------------------------------------------------|------------------------------------|
| [`cachestore.Storer`](../../../cachestore/README.md) | Redis cache for counters           |
| [`remoteaddr`](../remoteaddr/README.md)              | Client IP resolution               |
| [`auth`](../auth/README.md)                          | User authentication context        |
| [`route.Options`](../../route/README.md)             | Per-route rate limit configuration |
