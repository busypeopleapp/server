# middlewares/auth

HTTP middleware that extracts and validates Bearer tokens, enriches the request context with session and user data, and provides input structs for route-level authorization checks.

## Overview

The `auth` middleware intercepts incoming requests, extracts a `Bearer` token from the `Authorization` header, validates it through the `auth.Handler`, and looks up the associated user via the cache store. On success, the session, token, and user are injected into the request context. Downstream handlers and input parsers can then retrieve them using the provided context accessors.

If no `Authorization` header is present, the request passes through without enrichment (anonymous access). Invalid tokens or lookup failures return a `BadAuthentication` error response.

The bearer token may also be an [integration's](../../../integrations/README.md) access token: the request then runs as the integration's bot (see [Integration tokens](#integration-tokens)).

## Middleware flow

1. Extract `Authorization` header
2. If empty, call next handler (anonymous)
3. Validate `Bearer` scheme (case-insensitive)
4. A token that is not shaped as a session token (a JWT: three dot-separated parts) is an integration token: see [Integration tokens](#integration-tokens). A session token never costs an integration lookup.
5. Parse and validate the token via `auth.Handler.ParseToken`
6. Look up the user via `cachestore.Storer.GetUser`. An inactive (deactivated) user's session is refused with `401 SessionEnded`, `data.end_reason` `account_deactivated`: deactivating a user ends their sessions, and one that was missed is refused all the same
7. Inject session, token, and user into context
8. For an instance admin whose session did not pass a second factor, note what it lacks when the instance requires one of its admins (see [Second factors](#second-factors))
9. Call next handler

## Integration tokens

1. `Integrations.Authenticate` reads the token. Unknown or expired: `401 BadAuthentication`. Integrations off (instance, plan or workspace switch): `403 IntegrationsOff`, its detail naming the switch.
2. `Integrations.CountCall` counts the call against the integration's calls per minute (`integrations.calls_per_minute`). Past it: `429 RateLimited` with `Retry-After` (seconds to the next minute). A count that fails lets the call through. A route with `route.WithoutIntegrationCount()` is not counted: `SetRoutes`, which the server calls before it starts, tells them.
3. The bot is read (`Users.Get`) and put in the context as the user, with the token and the `integrations.Access` (`integrations.GetAccess`). There is no session: the input checks give the bot's input a `Session` naming the bot only.
4. When the request ends, the call is recorded (`Integrations.RecordCall`): the route's template (never the path), the scope it declares, the status, the outcome, the last identifier of the path and the duration. Of the calls refused past the rate limit, only the first of each minute goes to the history; all count in the metrics.

A route opens to integration tokens only with a scope ([`route.WithScope`, `route.WithAnyIntegration`](../../route/README.md#integration-scopes)). The [rest server](../../README.md) checks it before decoding the input, and the input checks again:

| Function            | Description                                                                                                                        |
|---------------------|------------------------------------------------------------------------------------------------------------------------------------|
| `IsIntegration`     | Whether the request runs with an integration's token                                                                               |
| `CheckIntegration`  | `403 IntegrationScope` when the route's scope is missing (no details) or not held by the token (details: the scope); nil otherwise |
| `RefuseIntegration` | `403 IntegrationScope` for any integration token: admin inputs, raw routes                                                         |
| `RequireScope`      | `403 IntegrationScope` when an integration's token does not hold a scope, for handlers that decide by what they read (files)       |

A refused call is recorded as `denied`.

## Context accessors

| Function     | Return type           | Description                                 |
|--------------|-----------------------|---------------------------------------------|
| `GetToken`   | `string`              | Bearer token (empty if unauthenticated)     |
| `GetSession` | `*repository.Session` | Session from token (nil if unauthenticated) |
| `GetUser`    | `*repository.User`    | Authenticated user (nil if unauthenticated) |

Context setters (`WithToken`, `WithSession`, `WithUser`) are also exported for testing and internal use.

## Input authorization structs

These structs are embedded in route input types to enforce auth requirements. Each implements a `Check(r *http.Request) error` method called by generated input parsers.

| Struct                       | Requires              | Description                                        |
|------------------------------|-----------------------|----------------------------------------------------|
| `MaybeAuthenticatedUser`     | nothing               | Populates session/user if present, always succeeds |
| `AuthenticatedUser`          | valid session + user  | Returns `Forbidden` if not authenticated           |
| `AuthenticatedInstanceAdmin` | authenticated + admin | Returns `Forbidden` if not an instance admin       |

With an integration token, `MaybeAuthenticatedUser` and `AuthenticatedUser` run `CheckIntegration` first and accept the bot without a session; `AuthenticatedInstanceAdmin` always refuses it (`403 IntegrationScope`).

## Second factors

A session `restricted` to adding a second factor (`mfa_enrollment`, opened in a workspace that requires one by a user who has none) passes only the routes registered with [`route.WithAllowedInRestrictedSession()`](../../route/README.md#route-options): the inputs answer `403 MfaEnrollmentRequired` on the others.

When the instance requires a second factor of its admins ([`auth.mfa_required_for_instance_admins`](../../../mfa/README.md#settings)), `AuthenticatedInstanceAdmin` refuses a session that did not pass one: `401 MfaRequired` (sign in again with it) when the admin has a factor, `403 MfaEnrollmentRequired` when they must add one first. The middleware reads the policy only for instance admins whose session has no second factor; when it cannot, the admin routes answer `401 MfaRequired`.

The [saas middleware](../saas/README.md) adds `AuthenticatedSaaS`, for the routes a SaaS that sells workspaces of the instance calls: it checks a SaaS token, not a session.

### Usage in input structs

```go
type GetInput struct {
    auth.AuthenticatedUser // requires login

    // ... other fields
}

type ListInput struct {
    auth.MaybeAuthenticatedUser // optional login

    // ... other fields
}

type AdminInput struct {
    auth.AuthenticatedInstanceAdmin // requires instance admin

    // ... other fields
}
```

## Dependencies

| Dependency                                           | Description                                  |
|------------------------------------------------------|----------------------------------------------|
| [`auth.Handler`](../../../auth/README.md)            | Token parsing and session validation         |
| [`db.Handler`](../../../db/README.md)                | Database access for user lookup              |
| [`cachestore.Storer`](../../../cachestore/README.md) | Cached user retrieval                        |
| [`Integrations`](../../../integrations/README.md)    | Integration tokens, rate limit, call history |
| [`MFA`](../../../mfa/README.md)                      | The instance admins' second factor policy    |
| `*zap.Logger`                                        | Structured logging                           |

## fx integration

```go
fx.New(
    auth.Module,
    // ...
)
```
