# resources/mfa

The users' second factors: adding and removing them, recovery codes, trusted browsers, and the instance admins' reset. Its routes are served under `/users`.

## Endpoints

| Method | Path                                      | Auth                                                             | Status | Description                                       |
|--------|-------------------------------------------|------------------------------------------------------------------|--------|---------------------------------------------------|
| GET    | `/users/me/mfa`                           | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `200`  | The user's factors, recovery codes left, browsers |
| POST   | `/users/me/mfa/totp`                      | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `200`  | Start adding an authenticator app                 |
| POST   | `/users/me/mfa/totp/confirm`              | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `201`  | Confirm it with a code                            |
| POST   | `/users/me/mfa/webauthn/options`          | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `200`  | Start adding a security key                       |
| POST   | `/users/me/mfa/webauthn`                  | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `201`  | Add it from the browser's credential              |
| DELETE | `/users/me/mfa/{factor_id}`               | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `204`  | Remove a factor                                   |
| POST   | `/users/me/mfa/recovery-codes`            | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `201`  | Replace the recovery codes                        |
| DELETE | `/users/me/trusted-browsers/{browser_id}` | [`AuthenticatedUser`](../../middlewares/auth/README.md)          | `204`  | Stop trusting a browser                           |
| DELETE | `/users/{user_id}/mfa`                    | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `204`  | Remove every second factor of a user              |

`GET /users/me/mfa` and the enrollment routes serve a session restricted to adding a second factor (`restricted: mfa_enrollment`, see [sessions](../sessions/README.md#second-factor)).

## Recent sign-in

Adding or removing a factor and replacing the recovery codes need a recent sign-in, within five minutes: a stolen session must not be enough to change them. Otherwise the answer is `403 RecentAuthRequired`: confirm it is the user at [`POST /sessions/reauth`](../sessions/README.md#post-reauth--confirm-it-is-the-user) first. A session that just signed in (a restricted one included) is recent. Forgetting a browser makes signing in harder and needs none.

## Adding an authenticator app

`POST /users/me/mfa/totp` answers `ceremony`, `uri` (`otpauth://`, to show as a QR code), `secret` (base32, to type) and `expires` (ten minutes). `POST /users/me/mfa/totp/confirm` takes `ceremony`, a `code` the app shows and an optional `name` (`Authenticator app` by default). It answers `factor` and, with the user's first factor, `recovery_codes`, shown once (`null` otherwise). The session then counts as having passed a second factor, which lifts its restriction. A wrong code is `401 MfaInvalid`, an unknown or expired ceremony `404 NotFound`, and authenticator apps turned off on the instance `403 Forbidden`.

## Adding a security key

`POST /users/me/mfa/webauthn/options` answers `ceremony`, `options` (the `publicKey` object to pass to `navigator.credentials.create`, W3C JSON form, base64url) and `expires` (ten minutes). `POST /users/me/mfa/webauthn` takes `ceremony`, `credential` (the `PublicKeyCredential` it gave, `toJSON()`) and an optional `name` (`Security key` by default), and answers as the app's confirmation. Both must come from the same address: a key belongs to the instance's domain and is checked against the workspace's address. An invalid credential, or a key already added, is `401 MfaInvalid`; the other errors are the app's. `GET /users/me/mfa` lists in `kinds` what the instance lets users add (`totp`, `webauthn`).

## Recovery codes and browsers

`POST /users/me/mfa/recovery-codes` answers ten new codes, once; the old ones stop working (`422 MfaNotSetUp` without a factor). Removing the last factor drops the codes and the trusted browsers. Each trusted browser lists its `workspace`, `user_agent`, `created`, `last_used` and `expires`.

## Reset

`DELETE /users/{user_id}/mfa` removes every factor, recovery code and trusted browser of a user who lost them all, for an instance admin; it is written to the admin logs.

## Dependencies

| Dependency                        | Description                                          |
|-----------------------------------|------------------------------------------------------|
| [`Auth`](../../../auth/README.md) | Lifts a session's restriction once a factor is added |
| [`MFA`](../../../mfa/README.md)   | The users' second factors                            |
| `*zap.Logger`                     | Structured logging                                   |
| [`rest.Server`](../../README.md)  | HTTP server for route registration                   |

## fx integration

```go
fx.New(
    mfa.Module,
    // ...
)
```
