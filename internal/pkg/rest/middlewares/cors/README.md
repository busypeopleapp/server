# middlewares/cors

HTTP middleware that handles [CORS (Cross-Origin Resource Sharing)](https://developer.mozilla.org/en-US/docs/Web/HTTP/CORS) preflight and response headers based on configured origins and per-route header definitions.

## Overview

The `cors` middleware inspects the `Origin` header on incoming requests, validates it against a configurable allow-list (exact matches, wildcard patterns, or allow-all), and sets the appropriate CORS response headers. On `OPTIONS` preflight requests, it responds with `204 No Content` and the negotiated `Access-Control-Allow-*` headers. On normal requests, it sets `Access-Control-Expose-Headers` so browsers can read custom response headers.

## Configuration

Environment variables (prefix `CORS_`):

| Variable       | Type     | Default | Description                                                        |
|----------------|----------|---------|--------------------------------------------------------------------|
| `CORS_ORIGINS` | `string` | `""`    | Comma-separated allowed origins. `*` for all. Empty disables CORS. |
| `CORS_DEBUG`   | `bool`   | `false` | Enable debug logging for origin matching and request validation    |
| `CORS_MAX_AGE` | `uint16` | `300`   | Preflight cache duration in seconds (1-600)                        |

### Origin matching

Origins are parsed from `CORS_ORIGINS` and sorted into three categories:

| Pattern  | Example                   | Behavior                     |
|----------|---------------------------|------------------------------|
| `*`      | `*`                       | Allow all origins            |
| Exact    | `https://app.example.com` | Exact string match           |
| Wildcard | `https://*.example.com`   | Glob-style wildcard matching |

Duplicate origins are compacted and values are trimmed of whitespace.

**Warning:** Using `*` allows any website to make authenticated cross-origin requests to the API. This effectively disables CORS protection and should only be used in development. In production, always list explicit origins.

**Performance note:** Exact origins are matched via a sorted-slice lookup, while wildcard patterns require iterating and glob-matching each pattern on every request. Prefer exact origins when possible; reserve wildcards for cases where subdomains are truly dynamic.

## Middleware flow

1. Validate origin against allow-list
2. Validate preflight request method and headers against route configuration
3. Set common CORS headers (`Allow-Origin`, `Allow-Credentials`, `Max-Age`)
4. For `OPTIONS` preflight: set `Allow-Methods` and `Allow-Headers`, respond `204`
5. For normal requests: set `Expose-Headers`, call next handler

## Origin check for WebSockets

WebSocket handshakes are not covered by CORS. `AllowsOrigin(r)` reports whether a request's `Origin` is one of the allowed origins, with the same rules as the middleware; the realtime socket uses it to refuse other origins.

## Per-route header registration

Routes register their custom headers at init time via generated code:

```go
cors.RegisterPathHeaders("/users", http.MethodGet, inHeaders, outHeaders)
```

These are merged with the default headers when building the CORS configuration.

### Default headers

| Direction | Headers                                                                                                                                        |
|-----------|------------------------------------------------------------------------------------------------------------------------------------------------|
| Request   | `Authorization`, `Content-Type`, `X-BusyPeople-Locale`, `X-Request-ID`, `X-BusyPeople-Workspace`, `X-BusyPeople-Client`, `X-BusyPeople-Device` |
| Response  | `Content-Type`, `X-BusyPeople-Locale`, `X-Request-ID`, `Retry-After`, `X-Ratelimit-Limit`, `X-Ratelimit-Remaining`, `X-Ratelimit-Reset`        |

Paginated routes additionally expose `Accept-Ranges`, `Content-Range`, and `Link`.

## Dependencies

| Dependency    | Description                     |
|---------------|---------------------------------|
| `*zap.Logger` | Structured logging (debug mode) |

## fx integration

```go
fx.New(
    cors.Module,
    // ...
)
```
