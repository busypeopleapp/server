# resources/validations

REST endpoints for input validation.

## Overview

The `validations` resource exposes endpoints for validating user input against configured rules without performing any mutation.

## Endpoints

| Method | Path                    | Auth                                                         | Status | Description         |
|--------|-------------------------|--------------------------------------------------------------|--------|---------------------|
| POST   | `/validations/password` | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | Validate a password |

## POST /password — Validate a password

Checks whether a password meets the configured password policy and returns a strength score.

| Field      | Source | Type     | Required | Description          |
|------------|--------|----------|----------|----------------------|
| `password` | body   | `string` | yes      | Password to validate |

### Response

| Field      | Type       | Description                                      |
|------------|------------|--------------------------------------------------|
| `valid`    | `bool`     | Whether the password passes the policy           |
| `score`    | `float32`  | Strength score from `0` to `1`                   |
| `messages` | `[]string` | Validation error messages (empty when valid)     |

Score values:

- `0` — password is invalid
- `0` to `1` — ratio of entropy bits to the configured strong entropy threshold
- `0.5` — valid but no strong entropy threshold is configured
- `1` — password meets or exceeds the strong entropy threshold

## Dependencies

| Dependency                                | Description         |
|-------------------------------------------|---------------------|
| [`auth.Handler`](../../../auth/README.md) | Password validation |
| `*zap.Logger`                             | Structured logging  |
| [`rest.Server`](../../README.md)          | Route registration  |

## fx integration

```go
fx.New(
    validations.Module,
    // ...
)
```
