# resources/signin

The routes of the sign-in at social providers and at the workspaces' identity providers ([signin](../../../signin/README.md), [connections](../../../connections/README.md)): the browser's start and the provider's callback, the start of a link or a re-authentication for a signed-in user, and the providers' state for the instance admin. Its routes are served under `/auth`.

## Endpoints

| Method   | Path                               | Auth                                                                  | Status | Description                                                                           |
|----------|------------------------------------|-----------------------------------------------------------------------|--------|---------------------------------------------------------------------------------------|
| GET      | `/auth/providers`                  | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `200`  | The providers: offered, configured, redirect URL to register                          |
| POST     | `/auth/{provider}/link`            | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | A one-time start URL to link the provider or confirm it is the user                   |
| GET      | `/auth/{provider}/start`           | none (raw route)                                                      | `302`  | Starts a sign-in: to the provider                                                     |
| GET POST | `/auth/{provider}/callback`        | none (raw route)                                                      | `303`  | The provider's answer: back to the web app                                            |
| POST     | `/auth/sso/{connection}/link`      | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | As `/auth/{provider}/link`, at a workspace's identity provider                        |
| GET      | `/auth/sso/{connection}/start`     | none (raw route)                                                      | `302`  | As `/auth/{provider}/start`, at a workspace's identity provider                       |
| GET POST | `/auth/sso/{connection}/callback`  | none (raw route)                                                      | `303`  | As `/auth/{provider}/callback`, from a workspace's identity provider                  |
| GET      | `/auth/saml/{connection}/start`    | none (raw route)                                                      | `302`  | As `/auth/{provider}/start`, at a workspace's SAML identity provider                  |
| POST     | `/auth/saml/{connection}/acs`      | none (raw route)                                                      | `303`  | The SAML identity provider's answer (assertion consumer service): back to the web app |
| GET      | `/auth/saml/{connection}/metadata` | none (raw route)                                                      | `200`  | The SAML connection's metadata, for its identity provider                             |

`{provider}` is `google`, `apple`, `microsoft`, `linkedin` or `github`; another one is `404`. `{connection}` is the id of one of the workspace's identity providers: OpenID Connect under `/auth/sso` (the provider `oidc:<id>` of the sign-in, in the web app's callback too), SAML under `/auth/saml` (`saml:<id>`); `POST /auth/sso/{connection}/link` takes either kind. LDAP identity providers have no routes here: they sign in with [`POST /sessions`](../sessions/README.md#sign-in-at-an-ldap-directory) and cannot be linked (`403 Forbidden`). An id that is not one is `404`, a connection that cannot sign in, or of another workspace, goes back with `method_not_allowed`.

## GET /providers — Providers

For each provider, in display order: `provider`, `name`, `enabled` (its switch, the instance setting `auth.methods.<provider>`), `configured` (its credentials are set: it is offered only with both) and `callback_url`, to register at the provider (`<REST_PUBLIC_URL>/auth/<provider>/callback`). The settings themselves are edited with the [settings routes](../settings/README.md).

## POST /{provider}/link — Start a link or a re-authentication

Takes `intent` and an optional `return` (a path of the web app, at most 512 characters):

- `link` links an identity of the provider to the user's account. It needs a recent sign-in (`403 RecentAuthRequired`, see [`POST /sessions/reauth`](../sessions/README.md#post-reauth--confirm-it-is-the-user)). The web app's callback then carries no code: the identity is linked, or `error` says why not (`identity_taken`...).
- `reauth` confirms it is the user with a provider already linked to their account. The callback carries `code`, to send as `signin_code` to `POST /sessions/reauth`.

It answers `start_url`, a one-time address valid two minutes, for a top-level navigation. A provider the workspace does not offer is `403 Forbidden`. `POST /sso/{connection}/link` does the same at a workspace's identity provider, OpenID Connect or SAML (`403 Forbidden` for an unknown one): it links an identity only to an account whose email is on a domain the workspace verified (`domain_not_verified` otherwise).

## GET /{provider}/start — Start a sign-in

The login page's links (`start_url` of [`GET /workspaces/by_slug/{slug}`](../workspaces/README.md#get-by_slugslug--get-workspace-by-slug)), with the query `workspace` (its id), and optionally `return`, and `intent=activate` with `activation` (the invitation's token) from the invitation page; or a `ticket` of `POST /{provider}/link`. It sets the `busypeople_signin` cookie and redirects to the provider. A sign-in that cannot start goes back to the workspace's `/auth/callback` with `error`; without a known workspace, it answers a plain error page (`400`).

## GET, POST /{provider}/callback — Provider's answer

The provider redirects here (Apple posts a form). It clears the cookie and redirects (`303`) to the workspace's `/auth/callback`, with `provider`, `intent`, `return` when given, and `code` or `error` (see [signin](../../../signin/README.md#errors-shown-to-the-user)). An unknown or expired state answers a plain error page (`400`), a failure that cannot go back a `500` page.

## SAML routes

- `GET /saml/{connection}/start` starts a sign-in as `GET /{provider}/start`, with a signed authentication request (HTTP-Redirect binding) whose `RelayState` is the sign-in's state.
- `POST /saml/{connection}/acs` is the assertion consumer service: the identity provider's form posts `SAMLResponse` and `RelayState` (HTTP-POST binding, 512 KiB at most), answered as `/{provider}/callback`.
- `GET /saml/{connection}/metadata` serves the connection's metadata (`application/samlmetadata+xml`): its entity ID (this URL), its assertion consumer service and its certificate, for signing and encryption. It is public, as identity providers fetch it, and served whether the connection is on or not; an unknown connection, or one that is not SAML, is `404`.

## Dependencies

| Dependency                            | Description                                    |
|---------------------------------------|------------------------------------------------|
| [`SignIn`](../../../signin/README.md) | The flow, the tickets and the providers' state |
| `*zap.Logger`                         | Structured logging                             |
| [`rest.Server`](../../README.md)      | HTTP server for route registration             |

## fx integration

```go
fx.New(
    signin.Module,
    // ...
)
```
