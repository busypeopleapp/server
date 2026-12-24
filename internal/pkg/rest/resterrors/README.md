# resterrors

Typed REST error handling with HTTP status mapping and i18n support.

## Overview

The `resterrors` package provides structured error types for REST API responses. Each `ErrorType` maps to an HTTP status code and a translatable error message. Errors can carry optional details and per-field validation messages.

Error types are defined in `errors.go` as a go-enum and generated into `errors.enum.go`. Each type maps to an HTTP status code and a translatable message. A typed constructor `NewXXX(details ...string)` is generated for each error type.

## Usage

### Creating errors

Each error type has a generated constructor that accepts optional detail strings:

```go
// Simple error
err := resterrors.NewNotFound()

// Error with details
err := resterrors.NewConflict("slug is already taken")

// Error with field-level messages
err := resterrors.NewInvalidRequest()
err.FieldError("email", "is required")
err.FieldError("name", "too short")
```

### From validator

`NewFromValidateInput` converts `validator.ValidationErrors` into a structured error with per-field messages. Supported tags: `required`, `email`, `min`, `max`, `oneof`.

```go
err := resterrors.NewFromValidateInput(ctx, validationErr)
```

### Sending to client

`Send` writes the error as JSON to an `http.ResponseWriter`, setting the appropriate status code and `Content-Type` header. Messages are translated using the request locale.

```go
restErr.Send(ctx, w)
```

## JSON format

```json
{
  "type": "InvalidRequest",
  "message": "Request parameters are invalid",
  "details": ["failed to validate values"],
  "fields": {
    "email": ["is required"],
    "name": ["too short"]
  }
}
```

Some errors carry `data`, typed in `ErrorData`: `MfaInvalid` and `GuestCodeInvalid` give `attempts_left` (`WithAttemptsLeft`), `RateLimit` gives `retry_in` in seconds to a guest asking for a code too soon, and to an admin sending a member's invitation again too soon (`WithRetryIn`), `EventCallNotOpen` when the call opens (`opens_at`), `SignInMethodRevoked` the session's `method` (`WithMethod`), `SessionEnded` why the session ended, `end_reason` (`signed_out`, `ended_elsewhere`, `password_changed`, `password_reset`, `ended_by_admin` or `account_deactivated`, `WithEndReason`), `AppUpdateRequired` (426) the kind of app refused and the oldest version of it the instance takes, `app_kind` and `min_version` (`WithAppUpdate`, see the [appversion middleware](../middlewares/appversion/README.md)).

## Adding a new error type

1. Add a new entry to the `ENUM(...)` block in `errors.go` with the format `ErrorCode // Status_code: Message in english`:

```go
ENUM(
Server          // 500: An internal server occurred, please try again later
// ...
TooManyRequests // 429: Too many requests, please slow down
)
```

2. Run `make generate` to regenerate `errors.enum.go` (creates the `GetMessage` and `GetStatus` methods).

3. Update `cmd/xgettext/main.go` to include the new error message for translation extraction (as noted in the comment at the top of `errors.go`).

4. Run `make i18n-update` to extract the new translatable string into `.pot`/`.po` files, then translate it.

## Metrics

Every error sent to a client is counted, whichever middleware or handler sent it ([metrics.go](metrics.go), `bp_rest_errors_...`).

| Metric  | Type    | Labels | Description                                               |
|---------|---------|--------|-----------------------------------------------------------|
| `total` | counter | `type` | Errors sent, by error type (`NotFound`, `RateLimit`, ...) |

## i18n

Error messages and details are translated at send time via `Send()`, using the request's locale from context.

- **Error type messages** use the `rest errors` i18n context (translated automatically via the generated `GetMessage`).
- **Field validation messages** use the `validation error` i18n context.
- **Custom details and field errors** passed as string literals are translated only if they go through `locale.Get(ctx).Get(...)` / `GetC(...)` in the handler before being attached to the error. The `Send` method translates the top-level `Message` but passes `Details` and `Fields` as-is.

Example of a translated field error in a handler:

```go
loc := locale.Get(ctx)
restErr := resterrors.NewInvalidRequest()
restErr.FieldError("slug", loc.Get("slug is not valid"))
return route.Response{}, restErr
```
