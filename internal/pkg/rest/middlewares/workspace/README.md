# middlewares/workspace

HTTP middleware that resolves the workspace from the request header and provides input structs for route-level workspace authorization checks.

## Overview

The `workspace` middleware reads the `X-Busypeople-Workspace` header, looks up the workspace via the workspaces handler, and stores it in the request context. If no header is present, the request passes through without a workspace (anonymous/non-workspace access). Invalid IDs return `400 Bad Request`, unknown workspaces return `404 Not Found`.

Downstream handlers and input parsers retrieve the workspace using the `GetWorkspace` context accessor or by embedding the provided input authorization structs.

## Middleware flow

1. Read `X-Busypeople-Workspace` header
2. If empty, call next handler (no workspace), unless the request carries an [integration's token](../auth/README.md#integration-tokens): its workspace is then used
3. Parse and validate the workspace ID
4. Refuse a session opened in another workspace, or outside any workspace
5. Look up the workspace via `workspaces.Handler.Get`
6. Refuse a session whose user's email is outside the workspace's allowed email domains
7. Refuse a session signed in with a method the workspace no longer allows
8. Refuse a session without a second factor where the workspace requires one
9. Inject workspace into context
10. Call next handler

An integration's token names its workspace: a header naming another workspace answers `403 Forbidden`.

## Sessions are bound to their workspace

A session works only in the workspace it was opened in (`sessions.workspace`, set from the header of `POST /sessions`). The middleware answers `401 SessionWrongWorkspace` when the header names another workspace, and when any header comes with a session opened outside a workspace (on the instance's own address). A session opened outside a workspace reaches only the routes that need none: without the header, a request runs outside any workspace, whatever its session.

The check runs on every request carrying the header, before the route's input: no input type can bypass it. Instance admins get no exception either: they never reach a workspace they are not a member of.

## Allowed email domains

When the workspace sets [`auth.allowed_email_domains`](../../../workspacesettings/README.md#sign-in-settings), a session whose user's email is outside them answers `401 EmailDomainNotAllowed`, on every request. Members already in the workspace are refused from the next request after the change; they stay members, so adding their domain back lets them in again. Integrations and bots have no email and are never refused. The domains are read from the workspace settings' cache.

## Sign-in methods

A session records how its user signed in (`password`, a provider such as `google`, or `oidc:<connection id>`, `saml:<connection id>` or `ldap:<connection id>`). When the workspace no longer allows that method, the session answers `401 SignInMethodRevoked` with `data.method`, on every request: its user signs in again another way.

| Method                                                                 | No longer allowed when                                                                                                                             |
|------------------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------|
| `oidc:<connection id>`, `saml:<connection id>`, `ldap:<connection id>` | The [connection](../../../connections/README.md) is off, removed, another workspace's, or its plan or the instance no longer allows it             |
| `password`                                                             | The workspace turned passwords off while one of its connections can sign in ([password sign-in](../../../connections/README.md#password-sign-in))  |
| A provider                                                             | Its [`auth.methods.<method>`](../../../signin/README.md#settings) setting is off, which it also reads as while the instance turns the provider off |

A method without such a setting is not checked.

## Second factor

In a workspace that requires a second factor ([`auth.mfa_required`](../../../mfa/README.md#settings), while the instance allows one), a session that did not pass one answers `401 MfaRequired`, on every request: its user signs in again with their second factor, or, without one, gets a session restricted to adding one. A restricted session passes here: its routes are limited by the [auth inputs](../auth/README.md#second-factors). Integrations have no session and are never refused.

## Context accessors

| Function        | Return type       | Description                                  |
|-----------------|-------------------|----------------------------------------------|
| `GetWorkspace`  | `wsPkg.Workspace` | Workspace from context (nil if not set)      |
| `WithWorkspace` | `context.Context` | Returns context with the given workspace set |

## Input authorization structs

These structs are embedded in route input types to enforce workspace requirements. Each implements a `Check(r *http.Request) error` method called by generated input parsers.

| Struct                        | Requires                                                         | Error on failure               |
|-------------------------------|------------------------------------------------------------------|--------------------------------|
| `OptionalWorkspace`           | nothing                                                          | never fails                    |
| `ValidWorkspace`              | workspace header present and valid, its state allowing the route | `404 Not Found`, `403` (state) |
| `AuthenticatedWorkspaceUser`  | valid workspace + authenticated member                           | `403 Forbidden`                |
| `AuthenticatedWorkspaceAdmin` | valid workspace + authenticated admin                            | `403 Forbidden`                |

The user inputs accept an integration's bot on the routes opened to integrations (see the [auth middleware](../auth/README.md#integration-tokens)); the admin input always refuses integration tokens (`403 IntegrationScope`).

### Workspace states

`ValidWorkspace`, and so every struct embedding it, refuses a route the workspace's [state](../../../workspaces/README.md#states) does not allow, whoever the caller is:

| State       | Runs                                                                                    | Refused with            |
|-------------|-----------------------------------------------------------------------------------------|-------------------------|
| `active`    | every route                                                                             |                         |
| `read_only` | reads (`GET`, `HEAD`, `OPTIONS`) and the routes registered with `WithAllowedInReadOnly` | `403 WorkspaceReadOnly` |
| `locked`    | only the routes registered with `WithAllowedInLocked`                                   | `403 WorkspaceLocked`   |

The router passes the route's [`WorkspaceStates`](../../route/README.md#workspace-states) in the request context. `OptionalWorkspace` checks no state: the routes using it are not about the workspace's content.

### Usage in input structs

```go
type GetInput struct {
    workspace.ValidWorkspace // requires a workspace

    // ... other fields
}

type PatchInput struct {
    workspace.AuthenticatedWorkspaceAdmin // requires workspace admin

    // ... other fields
}

type PostInput struct {
    workspace.OptionalWorkspace // workspace is optional
    
    // ... other fields
}
```

## Dependencies

| Dependency                                            | Description                                                              |
|-------------------------------------------------------|--------------------------------------------------------------------------|
| [`auth.Handler`](../../../auth/README.md)             | Session/token validation for auth checks                                 |
| [`workspaces.Handler`](../../../workspaces/README.md) | Workspace lookup by ID                                                   |
| [`Settings`](../../../workspacesettings/README.md)    | The workspace's allowed email domains, and the sign-in methods it allows |
| [`MFA`](../../../mfa/README.md)                       | Whether the workspace requires a second factor                           |
| [`Connections`](../../../connections/README.md)       | Whether the sessions of a connection, and of a password, still work      |
| `*zap.Logger`                                         | Structured logging                                                       |

## fx integration

```go
fx.New(
    workspace.Module,
    // ...
)
```
