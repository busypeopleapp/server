# resources/identities

The identities at social providers and at the workspaces' identity providers linked to the user's account ([signin](../../../signin/README.md)). Its routes are served under `/users`.

## Endpoints

| Method | Path                                 | Auth                                                    | Status | Description                  |
|--------|--------------------------------------|---------------------------------------------------------|--------|------------------------------|
| GET    | `/users/me/identities`               | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `200`  | The identities, oldest first |
| DELETE | `/users/me/identities/{identity_id}` | [`AuthenticatedUser`](../../middlewares/auth/README.md) | `204`  | Unlink an identity           |

Linking one goes through the provider: [`POST /auth/{provider}/link`](../signin/README.md#post-providerlink--start-a-link-or-a-re-authentication) (or `POST /auth/sso/{connection}/link`) with intent `link`. An identity is also linked on its first sign-in, when the provider vouches for the account's email.

## GET /me/identities — List identities

Each identity: `id`, `provider` (`oidc:<id>`, `saml:<id>` or `ldap:<id>` for a workspace's identity provider), `name` (the provider's, or the identity provider's), `connection` (a workspace's identity provider: `id`, `workspace` and `name`, empty once removed; `null` for a social provider), `email` (the provider's, at the last sign-in), `created`, `last_used` and `removable`.

## DELETE /me/identities/{identity_id} — Unlink an identity

`removable` is false for the last way to sign in of an account without password: unlinking it is `422 LastSignInMethod` (set a password first, from a password reset). Another user's or an unknown identity is `404 NotFound`.

## Dependencies

| Dependency                            | Description                        |
|---------------------------------------|------------------------------------|
| [`SignIn`](../../../signin/README.md) | Lists and unlinks the identities   |
| `*zap.Logger`                         | Structured logging                 |
| [`rest.Server`](../../README.md)      | HTTP server for route registration |

## fx integration

```go
fx.New(
    identities.Module,
    // ...
)
```
