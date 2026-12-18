# mfa

Second factors of the users: authenticator apps (TOTP) and security keys or passkeys (WebAuthn), their recovery codes, the browsers they trust, and the challenge a sign-in passes when it needs a second factor.

## Overview

A user adds an authenticator app or a security key from their profile ([`/users/me/mfa`](../rest/resources/mfa/README.md)). From then on, a sign-in with valid credentials asks for one of them ([`POST /sessions`](../rest/resources/sessions/README.md#second-factor)), unless the browser is trusted in the workspace. The instance and each workspace can require a second factor.

## Factors

| Function                     | Description                                                                                                         |
|------------------------------|---------------------------------------------------------------------------------------------------------------------|
| `Instance.StartTOTP`         | Starts adding an authenticator app: an `Enrollment` (ceremony, `otpauth://` URI, base32 secret), kept ten minutes   |
| `Instance.ConfirmTOTP`       | Adds it once a code matches; the user's first factor comes with new recovery codes, returned once                   |
| `Instance.StartWebAuthn`     | Starts adding a security key: a `WebAuthnEnrollment` (ceremony, creation options), kept ten minutes                 |
| `Instance.ConfirmWebAuthn`   | Adds it from the credential the browser created; recovery codes as for an app                                       |
| `Instance.StartAssertion`    | Asks for one of the user's keys, outside a sign-in (`ErrNoFactor` without one)                                      |
| `Instance.VerifyAssertion`   | Checks the answer of `StartAssertion`; its ceremony is over either way                                              |
| `Instance.Factors`           | The user's factors, oldest first                                                                                    |
| `Instance.HasFactor`         | Whether the user has a factor of a kind the instance allows                                                         |
| `Instance.DeleteFactor`      | Removes a factor; removing the last one also drops the recovery codes and trusted browsers                          |
| `Instance.Verify`            | Checks a code: an app's (each time step once per factor, so a code cannot be replayed) or a recovery code (used up) |
| `Instance.NewRecoveryCodes`  | Replaces the recovery codes (`ErrNoFactor` without a factor)                                                        |
| `Instance.RecoveryCodesLeft` | How many recovery codes are not used                                                                                |
| `Instance.Reset`             | Removes every factor, code and trusted browser of a user, for an instance admin (admin log `update`, `mfa: reset`)  |

TOTP follows RFC 6238: SHA-1, 6 digits, 30 seconds, one step of skew either way (`TOTPCode`, `MatchTOTP`, `TOTPURI`). The secrets are encrypted with AES-GCM under the instance's sensitive key, as sensitive settings are ([sealed](../sealed/README.md)). Recovery codes (ten, written `xxxxx-xxxxx`; case, spaces and dashes are ignored) and device tokens are random and stored as SHA-256 hashes.

The user is told by mail, once the change is saved, when a factor is added (`mfa_factor_added`, with its name) or removed (`mfa_factor_removed`), when their recovery codes are replaced (`mfa_recovery_codes`; not the first ones, which come with the first factor), and when an instance admin resets them (`mfa_reset`). A mail that cannot be queued is logged and never fails the change.

### Security keys

WebAuthn goes through [go-webauthn](https://github.com/go-webauthn/webauthn). The options are the `publicKey` object of `navigator.credentials.create` or `.get`, and the browser's answers the `PublicKeyCredential` in its W3C JSON form (`toJSON`), base64url. The relying party ID is the instance's domain (`common.app_domain`, without its port), so that a key works on every workspace; the only origin accepted is the address of the session's workspace (the instance admin UI, `admin.<domain>`, without one; from `Workspaces.BuildLink`). Keys are not discoverable (no passkey autofill sign-in yet), user verification is preferred. The credential record (public key, sign count, flags) is stored as JSON, its id unique; each use stores the new sign count, and a count that goes back (a cloned key) is refused. A credential that does not verify, or a key already added, is `ErrInvalidCode`.

## Sign-in

`Instance.SignIn` decides what a sign-in with valid credentials (a `Pending`: user, workspace, long, method) needs, as an `Outcome`:

| Case                                                         | Outcome                                                         |
|--------------------------------------------------------------|-----------------------------------------------------------------|
| The user has a factor, the browser's device token is trusted | `MFA` true and a new `Device` token (the old one stops working) |
| The user has a factor                                        | A `Challenge`, optional only where no second factor is required |
| The user has none, the workspace requires one                | `EnrollmentRequired`: the session is restricted to adding one   |
| The user has none, nothing requires one                      | Nothing: the session opens                                      |

A challenge (`StartChallenge`) is kept five minutes and takes five codes (`PassChallenge`). With a security key among the user's factors, it carries the assertion options (`Challenge.WebAuthn`), and `KindWebAuthn` answers with the assertion: a wrong one is an `*InvalidAttemptError` with the attempts left (it wraps `ErrInvalidCode`), then `ErrTooManyAttempts`; an expired one is `ErrChallengeExpired`. `KindSkip` passes an optional challenge (`ErrSkipNotAllowed` otherwise), for the sign-in methods that come later (social sign-in).

`TrustBrowser` trusts a browser in a workspace after a second factor, for the workspace's trust days, and returns its device token; `UseTrustedBrowser` checks and rotates it; `TrustedBrowsers`, `DeleteTrustedBrowser` and `ForgetBrowsers` (a password reset) manage them.

## Settings

Instance settings, in the `auth` category:

| Key                                     | Type | Default | Description                                                                                    |
|-----------------------------------------|------|---------|------------------------------------------------------------------------------------------------|
| `auth.mfa_totp`                         | bool | `true`  | Users can add an authenticator app. Off, apps no longer count as a second factor (public)      |
| `auth.mfa_webauthn`                     | bool | `true`  | Users can add a security key or passkey. Off, keys no longer count as a second factor (public) |
| `auth.mfa_required_for_instance_admins` | bool | `false` | The instance admin routes need a session that passed a second factor                           |
| `auth.mfa_trust_days_max`               | int  | `30`    | Caps the workspaces' trust days, from 0 (no trusted browsers) to 365                           |

Workspace settings, in the `auth` category of [workspacesettings](../workspacesettings/README.md#sign-in-settings):

| Key                   | Kind | Default | Description                                                                                       |
|-----------------------|------|---------|---------------------------------------------------------------------------------------------------|
| `auth.mfa_required`   | bool | `false` | Every session in the workspace must have passed a second factor (while the instance allows one)   |
| `auth.mfa_trust_days` | int  | `30`    | How long a browser trusted after a second factor skips it; 0 turns it off, capped by the instance |

`Required`, `RequiredForInstanceAdmins`, `Enabled`, `EnabledKinds` and `TrustDays` read them. An admin cannot turn a requirement on without a second factor of their own (`MfaNotSetUp`, checked by the settings routes).

## Errors

| Error                 | Description                                                        |
|-----------------------|--------------------------------------------------------------------|
| `ErrKindDisabled`     | The instance turned this kind of factor off                        |
| `ErrNoSuchEnrollment` | Unknown or expired enrollment or assertion, or one of another user |
| `ErrInvalidCode`      | The code matches nothing, or the security key does not verify      |
| `ErrNoSuchFactor`     | The user has no such factor                                        |
| `ErrNoFactor`         | The user has no second factor                                      |
| `ErrNoSuchBrowser`    | The user trusts no such browser                                    |
| `ErrChallengeExpired` | Unknown or expired challenge                                       |
| `ErrTooManyAttempts`  | The challenge took all its attempts                                |
| `ErrSkipNotAllowed`   | Skipping a challenge that is not optional                          |

## Dependencies

| Dependency                                            | Description                                        |
|-------------------------------------------------------|----------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)                 | Records the instance admins' resets                |
| [`Settings`](../settings/README.md)                   | The instance's second factor policy                |
| [`WorkspaceSettings`](../workspacesettings/README.md) | A workspace's requirement and trust days           |
| [`Workspaces`](../workspaces/README.md)               | The workspace's address, the security keys' origin |
| [`Users`](../users/README.md)                         | The account a mail goes to                         |
| [`Mailing`](../mailing/README.md)                     | The mails about the second factors                 |
| [`db.Handler`](../db/README.md)                       | Factors, recovery codes and trusted browsers       |
| `settings.SensitiveKey`                               | Encrypts the TOTP secrets                          |
| [`cachestore.Storer`](../cachestore/README.md)        | Enrollments, challenges and their attempts         |
| `*zap.Logger`                                         | Structured logging                                 |

## fx integration

```go
fx.New(
    mfa.Module,
    // ...
)
```
