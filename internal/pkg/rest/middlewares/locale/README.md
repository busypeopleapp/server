# middlewares/locale

HTTP middleware that detects the request locale and injects it into the request context for downstream handlers and translators.

## Overview

The `locale` middleware resolves the client locale using two sources, in priority order:

1. **`X-BusyPeople-Locale` header** — explicit locale identifier (e.g. `fr_FR`)
2. **`Accept-Language` header** — standard browser language negotiation

If neither header provides a match, the locale defaults to `en_US`. The resolved locale is stored in the request context and echoed back in the `X-BusyPeople-Locale` response header.

## Detection flow

1. Read `X-BusyPeople-Locale` header
2. If present, match case-insensitively against known locales
3. If absent, parse `Accept-Language` with quality values and find the best match
4. Set the resolved locale in context and response header
5. Call next handler

## Accept-Language matching

The middleware parses `Accept-Language` quality values (e.g. `fr-FR;q=0.9,en-US;q=0.8`) and scores each locale:

| Match type     | Score       | Example                             |
|----------------|-------------|-------------------------------------|
| Exact          | `q`         | `fr-fr` matches `fr_FR`             |
| Language-only  | `q - 0.0001`| `fr` matches `fr_FR`                |
| No match       | skipped     |                                     |

The locale with the highest score wins.

## Context accessors

| Function | Return type          | Description                                         |
|----------|----------------------|-----------------------------------------------------|
| `GetID`  | `repository.Locale`  | Locale identifier (defaults to `en_US` if unset)    |
| `Get`    | `i18n.Locale`        | Full locale object for translations                 |

## Dependencies

| Dependency    | Description        |
|---------------|--------------------|
| `*zap.Logger` | Structured logging |

## fx integration

```go
fx.New(
    locale.Module,
    // ...
)
```
