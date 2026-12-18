# middlewares/saas

HTTP middleware and auth embed for the routes a SaaS that sells workspaces of the instance calls.

## Overview

The SaaS authenticates with a short-lived signed token (see [saas](../../../saas/README.md#authentication)), not with a user session. It sends it in the `X-Saas-Token` header (`HeaderName`, any case): the `Authorization` header carries the sessions of users, and the [auth middleware](../auth/README.md) refuses any other bearer token.

The middleware verifies nothing: it puts the `Verifier` in the request context (`WithVerifier`, `GetVerifier`). Routes embedding `AuthenticatedSaaS` in their input call it.

## Middleware flow

1. Put the verifier in the request context
2. Call next handler

## Input authorization structs

| Struct              | Requires         | Description                                                                                                                                                                                   |
|---------------------|------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `AuthenticatedSaaS` | valid SaaS token | `403 SaaSDisabled` while the `saas.enabled` setting is off or no public key is set, `401 BadAuthentication` for a missing or refused token, `403 IntegrationScope` for an integration's token |

```go
type UsageInput struct {
    saas.AuthenticatedSaaS // requires a SaaS token
}
```

The OpenAPI document describes it as the `saasToken` security scheme (an API key in the `X-Saas-Token` header).

## Dependencies

| Dependency                            | Description                                 |
|---------------------------------------|---------------------------------------------|
| [`Verifier`](../../../saas/README.md) | Verifies a SaaS token and records its `jti` |

## fx integration

```go
fx.New(
    saasMiddleware.Module,
    // ...
)
```
