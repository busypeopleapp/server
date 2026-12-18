# middlewares/timeout

HTTP middleware that enforces per-request deadlines using two context layers: a **read context** for input parsing and a **request context** for the full handler lifetime.

## Overview

Every request gets two timeout-bounded contexts:

1. **Read context** — short deadline for parsing headers, path/query params, and reading the JSON body. Consumed by the generated input parsers (`*.gen.go`) via `GetReadContext`. When it expires, the server returns **408 Request Timeout**.
2. **Request context** — longer deadline covering the entire handler execution. Passed as `r.Context()` to the handler chain. When it expires, the server returns **503 Service Unavailable**.

The read context is a child of the request context. If the request context expires, the read context is also cancelled.

```
request context (e.g. 30s)
  └── read context (e.g. 10s)
```

## Defaults

Defaults are configured via environment variables with the `REST_` prefix (see [`rest.Config`](../../config.go)):

| Env var                      | Field                | Default | Description                           |
|------------------------------|----------------------|---------|---------------------------------------|
| `REST_ROUTES_TIMEOUT`        | `DefaultTimeout`     | `30s`   | Default request timeout for all routes |
| `REST_READ_REQUEST_TIMEOUT`  | `DefaultTimeoutRead` | `10s`   | Default read timeout for all routes    |

Validation rules enforce `HeadersTimeout <= DefaultTimeoutRead <= DefaultTimeout`.

## Per-route overrides

Routes can override the defaults using route options in their registration:

```go
rest.AddRoute[MyInput](s, "resource", http.MethodPost, "/upload",
    d.HandleUpload,
    route.WithReadTimeout(30*time.Second),  // large request body
    route.WithRouteTimeout(60*time.Second), // long processing
)
```

| Option             | Description                                                                |
|--------------------|----------------------------------------------------------------------------|
| `WithReadTimeout`  | Override the read timeout for this route. Use for routes with large bodies. |
| `WithRouteTimeout` | Override the request timeout for this route. Use for long-running handlers. |

Validation ensures `ReadTimeout <= RouteTimeout` at registration time.

## Error responses

| Timeout          | HTTP status | Error type       | Cause sentinel     |
|------------------|-------------|------------------|--------------------|
| Read timeout     | 408         | `RequestTimeout` | `ErrReadTimeout`   |
| Request timeout  | 503         | `ServerTimeout`  | `ErrTimeout`       |

## Context accessors

| Function         | Description                                                                                |
|------------------|--------------------------------------------------------------------------------------------|
| `GetReadContext` | Returns the read context from the request context. Falls back to the original context if not set. |

Generated input parsers call `timeout.GetReadContext(r.Context())` to get the read-bounded context for input decoding. The request context (`r.Context()`) is passed directly to handlers.

## How it works

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
                   request arrives
                         │
              ┌──────────▼──────────┐
              │   timeout middleware │
              │                     │
              │  requestCtx (30s)   │
              │    └─ readCtx (10s) │
              └──────────┬──────────┘
                         │
              ┌──────────▼──────────┐
              │   input decoding    │◄── uses readCtx
              │   (goroutine+select)│    408 on timeout
              └──────────┬──────────┘
                         │
              ┌──────────▼──────────┐
              │   handler execution │◄── uses requestCtx
              │   (goroutine+select)│    503 on timeout
              └──────────┬──────────┘
                         │
                      response
```

</details>

Both input decoding (`decodeInput`) and handler execution (`timeoutHandler`) run in a goroutine with a select on the relevant context. This ensures the server always responds within the deadline, even if the operation blocks.

## Dependencies

- [`route.Options`](../../route/) — carries per-route `Timeout` and `ReadTimeout` values
- [`resterrors`](../../resterrors/) — `RequestTimeout` (408) and `ServerTimeout` (503) error types
