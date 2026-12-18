# middlewares/logger

HTTP middleware that injects request-scoped structured logging fields into the request context.

## Overview

The `logger` middleware extracts the request identifier and route path template, then stores them as `zap.Field` values in the request context. Downstream handlers retrieve a request-scoped logger via `logger.Get`, which enriches a base `*zap.Logger` with these fields.

This middleware does not produce log output itself — it prepares context fields for other code to use.

## Injected fields

| Field          | Source                       | Example                                |
|----------------|------------------------------|----------------------------------------|
| `request-id`   | `requestid.Get(ctx)`         | `01902a3b-4c5d-6e7f-8a9b-0c1d2e3f4a5b` |
| `request-path` | `mux.CurrentRoute` template  | `/users/{id}`                          |

## Usage

```go
// In a handler, get a request-scoped logger:
func handleRequest(w http.ResponseWriter, r *http.Request) {
    log := logger.Get(r.Context(), baseLogger)
    log.Info("processing request") // includes request-id and request-path
}
```

## Context accessor

| Function | Return type    | Description                                                         |
|----------|----------------|---------------------------------------------------------------------|
| `Get`    | `*zap.Logger`  | Returns base logger enriched with request fields from context       |

If called without the middleware (empty context), `Get` returns the base logger unchanged.

## Dependencies

| Dependency                                      | Description                     |
|-------------------------------------------------|---------------------------------|
| [`requestid`](../requestid/README.md)           | Provides per-request identifier |
| `gorilla/mux`                                   | Route path template extraction  |
