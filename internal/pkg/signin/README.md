# signin

Sign-in with social providers (Google, Apple, Microsoft, LinkedIn and GitHub) and with the workspaces' own OpenID Connect, SAML and LDAP identity providers ([connections](../connections/README.md)). It runs the OAuth 2.0 / OpenID Connect flow, or the SAML 2.0 one, with the provider, finds the account of the identity it gives, links identities to accounts, and hands the web app a one-time code that [`POST /sessions`](../rest/resources/sessions/README.md#sign-in-at-a-provider) trades for a session.

## Overview

The instance admin turns each provider on and pastes its credentials, from the provider's developer console ([setup](#provider-setup)). Each workspace can then turn a provider off for its members (`auth.methods.<provider>`). The login page of a workspace lists the providers it offers (`sign_in.providers` of [`GET /workspaces/by_slug/{slug}`](../rest/resources/workspaces/README.md#get-by_slugslug--get-workspace-by-slug)), each with its `start_url`.

An account is found by its identity, linked on a first sign-in: by the provider's subject (`auth_identities`, unique per provider and subject), else by its email, only when the provider vouches for it (`email_verified`; see [providers](#providers)). A user can also link a provider from their profile, and unlink one, never their last way to sign in ([identities](../rest/resources/identities/README.md)). Each link, from the profile or on a first sign-in, and each unlink, is told to the user by mail once saved (`sign_in_method_linked`, `sign_in_method_unlinked`, naming the provider or the identity provider); a mail that cannot be queued is only logged. No account is ever created by a sign-in: an unknown identity is refused (`unknown_account`).

## Flow

```
browser ── GET /auth/{p}/start?workspace=<id>[&return=/path][&intent=activate&activation=<token>]
       ◄── 302 to the provider, cookie busypeople_signin
browser ── the provider ── GET or POST /auth/{p}/callback?state&code
       ◄── 303 to <workspace>/auth/callback?provider&intent[&return]&code=<one-time code> | &error=<code>
web app ── POST /sessions {code}   (or POST /sessions/reauth {signin_code})
```

`Start` keeps the sign-in in the cache for ten minutes (`FlowTTL`), under its `state`: the workspace, the intent, the return path, an OpenID nonce and a PKCE verifier (not sent to Apple and LinkedIn, which do not take one). A random cookie (`busypeople_signin`: `HttpOnly`, `Secure`, `SameSite=None` since Apple answers with a cross-site POST) binds it to the browser: a callback without it is `state_expired`. A state works once.

`Callback` checks the provider's answer (the token, the ID token's signature, issuer, audience and nonce; LinkedIn leaves the nonce out of its ID tokens, so a LinkedIn token without one passes, bound by the state and the code exchange), and what the sign-in is for:

| Intent     | Started by                                                              | Outcome                                                                                           |
|------------|-------------------------------------------------------------------------|---------------------------------------------------------------------------------------------------|
| `signin`   | The login page                                                          | A code that opens a session in the workspace                                                      |
| `activate` | The invitation page, with its activation token                          | A code that activates the invited account (its activation token is used up) and opens its session |
| `link`     | A ticket of [`POST /auth/{p}/link`](../rest/resources/signin/README.md) | The identity is linked to the signed-in account; no code                                          |
| `reauth`   | A ticket of `POST /auth/{p}/link`                                       | A code that `POST /sessions/reauth` takes to confirm it is the user                               |

A ticket (`Ticket`) is a one-time start URL, valid two minutes, that starts a `link` or `reauth` sign-in for a signed-in user: a browser navigation carries no bearer token. The one-time code is valid two minutes (`CodeTTL`), once (`TradeSignIn`, `TradeReauth`).

### Desktop, mobile and command line apps

The desktop, mobile and command line apps sign in through the system browser, whatever the method (a passkey only works on the workspace's own address). Signed in there, the user clicks to open the app; the web app asks [`POST /sessions/app`](../rest/resources/sessions/README.md#post-app--hand-the-sign-in-to-a-desktop-mobile-or-command-line-app), which keeps a code with intent `app` (`AppCode`): the user, the workspace (none for an instance admin on the admin host), the browser session's method, second factor and `authenticated_at` (when it last proved who the user is), and the app's PKCE challenge (S256 only). The browser hands it to the app at its redirect, which is only the app's scheme `busypeople://auth/callback` or its loopback server `http://127.0.0.1:<port>/callback` (or `[::1]`, a port from 1024, no `localhost`: RFC 8252), else `ErrBadRedirect` (`CheckAppRedirect`). The app trades it with its verifier (`TradeApp`), in the same workspace (outside any for a code given outside any, if the user is still an instance admin), valid two minutes and once.

Out of band (`AppOOB`, `urn:ietf:wg:oauth:2.0:oob`), for an app that cannot take the code itself (a command line app over SSH), the browser shows the code and the user types it in the app. Such a code is short (`OOBCodeLength`, 12 characters of Crockford's base32, 60 bits) and lives ten minutes (`OOBCodeTTL`). `TradeApp` reads it whatever its case, spaces and dashes, with `O`, `I` and `L` read as `0`, `1` and `1`. The PKCE verifier, which never leaves the app, keeps it useless to anyone else. The app says what it is in `X-BusyPeople-Client` (`desktop`, `iphone`, `ipad`, `android`, `cli`), which names the session in the sessions list: a wrong verifier uses it up, a deactivated account gets nothing (`ErrInvalidCode`). Its session keeps the browser's method, so a workspace identity provider is checked again at its refreshes ([sessions of the identity providers](#sessions-of-the-identity-providers)). Its session also keeps the browser's `authenticated_at`, not the time of the trade: it counts as a recent sign-in (`auth.RecentAuthWindow`) no longer than the browser's session does, so opening the app from a browser signed in long ago gives no fresh confirmation. A code made before codes kept that time opens nothing (`ErrInvalidCode`). An `app` code is not a sign-in code, and the other way.

#### Confirming it is the user in an app

In an app, `POST /sessions/reauth` takes only a password or a code of an authenticator app: a security key or a passkey is bound to the workspace's address, which the app's page does not have, and a provider's round trip ends in the browser. The browser confirms instead, and hands its confirmation to the app over the same two legs, with intent `app_reauth` (`IntentAppReauth`):

```
app     ── opens the browser at the web app, intent reauth, with its PKCE challenge
browser ── POST /sessions/app {intent: reauth, code_challenge, redirect_uri, state}
       ◄── 403 RecentAuthRequired     (the browser session did not confirm within RecentAuthWindow:
                                       the web app confirms in the browser, with any method, and asks again)
       ◄── 201 {code, redirect}       (redirect_uri?code=…&state=…)
app     ── POST /sessions/reauth {code, code_verifier}, with its own session's token
       ◄── 200: the app session's authenticated_at is the browser's
```

`AppCode` keeps the code as for a sign-in (the user, the workspace or none, the browser session's `authenticated_at`, the PKCE challenge, the same redirects, `CodeTTL` or `OOBCodeTTL` out of band). `TradeAppReauth` takes it once with the verifier, for the app session's user and workspace, and returns the browser's `authenticated_at`, which the app session takes (never earlier than its own). Anything else (another user, another workspace, a wrong verifier, an expired or used code) is `ErrInvalidCode`, and the code is used up. An `app_reauth` code opens no session (`TradeApp`, `TradeSignIn`), and an `app` code confirms nothing (`TradeAppReauth`).

The return path is a path of the web app only (it starts with `/`, not `//`, at most 512 characters); anything else is dropped. The browser always goes back to the workspace's own address (`Workspaces.BuildLink`).

### Errors shown to the user

The callback carries `error` instead of `code`:

| Code                       | Cause                                                                                                                                                                                                    |
|----------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `access_denied`            | The user cancelled at the provider                                                                                                                                                                       |
| `unknown_account`          | No account has this identity, nor its email                                                                                                                                                              |
| `account_not_activated`    | The account was invited but its invitation is not accepted yet (outside intent `activate`): the identity proved the email, so it leaks nothing; a sign-in never activates it, the invitation's link does |
| `method_not_allowed`       | The instance or the workspace does not offer this provider                                                                                                                                               |
| `email_not_verified`       | No linked identity, and the provider does not vouch for the email                                                                                                                                        |
| `email_domain_not_allowed` | The account's email is outside the workspace's [allowed email domains](../workspacesettings/README.md#sign-in-settings)                                                                                  |
| `state_expired`            | The sign-in expired, was used, or comes from another browser; or the activation token is no longer valid                                                                                                 |
| `provider_error`           | The provider answered an error, or its answer did not verify                                                                                                                                             |
| `identity_taken`           | `link`: the identity is linked to another account                                                                                                                                                        |
| `wrong_account`            | `reauth`: the identity is not the signed-in user's; `activate`: it is not the invited account                                                                                                            |
| `domain_not_verified`      | A workspace's identity provider: the email is not on a domain the workspace [verified](../domains/README.md)                                                                                             |

A start or callback that does not name a known workspace (an unknown or forged state) cannot go back anywhere: it answers a plain error page (`400`).

## Providers

| Provider    | Protocol                           | Email trusted when                                                            | Counts as a second factor          |
|-------------|------------------------------------|-------------------------------------------------------------------------------|------------------------------------|
| `google`    | OpenID Connect, PKCE               | `email_verified`                                                              | no                                 |
| `apple`     | OpenID Connect, `form_post`        | `email_verified`, except private relay addresses (`privaterelay.appleid.com`) | yes (always on for Apple Accounts) |
| `microsoft` | OpenID Connect, PKCE, multi-tenant | `xms_edov`: the tenant verified the email's domain                            | when `amr` holds `mfa`             |
| `linkedin`  | OpenID Connect                     | `email_verified`                                                              | no                                 |
| `github`    | OAuth 2.0 and the REST API, PKCE   | The primary email is verified                                                 | no                                 |

Microsoft's email claim is whatever a tenant's admin typed: without `xms_edov`, the email never finds an account (nOAuth), and the user links Microsoft from their profile first. Its issuer must be the one of the token's tenant (`tid`). Apple's client secret is a JWT (ES256) the instance signs with its key, valid five minutes.

A sign-in at a provider that counts as a second factor opens a session that passed one (`mfa: true`); otherwise the user's second factor is proposed, and required only where the workspace requires one.

## Workspace identity providers

A workspace's [connection](../connections/README.md) is a provider named after its kind and id, `oidc:<connection id>`, `saml:<connection id>` or `ldap:<connection id>` (`ConnectionMethod`): its sessions' method is that name, and its identities are stored under it with their `connection`. An OpenID Connect connection's routes are `/auth/sso/<connection id>/start` and `/callback` (`SSOPath`); a SAML connection's are `/auth/saml/<connection id>/start`, `/acs` and `/metadata` (`SAMLPath`). Linking and re-authenticating go through `/auth/sso/<connection id>/link` for both (`ConnectionMethodOf`). An LDAP connection has no routes and no start URL: it signs in from the login page's email and password form ([LDAP connections](#ldap-connections)), and cannot be linked from a profile (`Ticket` is `ErrNotAllowed`). It is offered only in its own workspace, while it can sign in (`connections.MethodAllowed`); the login page lists it in `sign_in.connections` (`WorkspaceConnections`).

The flow is the providers' one, with the configuration of the connection: its issuer's discovery document (cached an hour), PKCE, a nonce, scopes `openid email profile offline_access` (`access_type=offline` instead for Google), the email from its `email_claim`, and `amr` (`mfa`, `otp`, `hwk`, `swk`, `sms`) as a second factor. A connection trusts an email only when it is on a domain the workspace verified: a first sign-in links the identity to the account of that email, and every sign-in, link or re-authentication refuses an account whose email is not covered (`domain_not_verified`).

### SAML connections

The SAML flow keeps the same sign-in under way, cookie and one-time code; only the exchange with the identity provider differs ([crewjam/saml](https://github.com/crewjam/saml)):

```
browser ── GET /auth/saml/<id>/start?workspace=<id>
       ◄── 302 to the IdP's single sign-on service (HTTP-Redirect), SAMLRequest signed, RelayState=<state>
browser ── the IdP ── POST /auth/saml/<id>/acs  SAMLResponse, RelayState   (HTTP-POST)
       ◄── 303 to <workspace>/auth/callback?provider&intent[&return]&code | &error
```

`Start` builds an authentication request signed with the connection's key (RSA-SHA256), asking for the identity provider's own NameID format, and keeps its ID with the sign-in. The response must be signed by a certificate of the identity provider's metadata (read at its URL at most an hour ago, or given whole), and is checked by the library: issuer, destination, audience (the connection's entity ID), validity window, and `InResponseTo` the request's ID; IdP-initiated responses are refused. An encrypted assertion is decrypted with the connection's key. Each assertion is accepted once: its ID is kept in the cache until it expires (`signin_saml_assertion:<hash>`).

The subject is the NameID; a transient one, which changes at each sign-in, is refused (`provider_error`). The email comes from the connection's `email_attribute`, else from the usual attributes (`email`, `mail`, the `emailaddress` claim, `urn:oid:0.9.2342.19200300.100.1.3`), else from a NameID that is an email. As for OpenID Connect, it is trusted only on a domain the workspace verified. The authentication context `multipleauthn` (and the SAML two-factor classes, the REFEDS MFA profile), or Entra ID's `authnmethodsreferences`, counts as a second factor. `SAMLMetadata` builds the connection's metadata, served for the identity provider.

### LDAP connections

`LDAPSignIn` checks an email and password at the workspace's directory, for [`POST /sessions`](../rest/resources/sessions/README.md#sign-in-at-an-ldap-directory): it tries the LDAP connection the user chose (`connection`; another workspace's or kind is `ErrBadCredentials`, one that cannot sign in `ErrNotAllowed`), else the workspace's LDAP connections that can sign in, only when the email is on a domain the workspace verified. With none, or when no directory knows the email, it is `ErrNoLDAP`, and the email signs in with its password: the login page keeps one form. A directory that refuses the password is `ErrBadCredentials`; one that cannot be reached, `ErrDirectoryUnavailable`. The password is never kept nor logged.

The identity is the directory entry's stable ID (see [connections](../connections/README.md#configuration-of-an-ldap-connection)), found or linked as a provider's: a first sign-in links it to the account of the directory's email, covered by a verified domain; an invited account is not activated (`account_not_activated`, `401 AccountNotActivated` at `POST /sessions`). The second factor is then required, as after a password.

Attempts are limited before the directory is asked: `MaxLDAPAttemptsPerAccount` (10) per email and `MaxLDAPAttemptsPerAddress` (50) per IP address in `LDAPAttemptsWindow` (15 minutes, a fixed window from the first attempt: attempts made meanwhile never extend it), in the cache (`signin_ldap_account:<hash>`, `signin_ldap_address:<hash>`); over them, `ErrTooManyAttempts`.

`ReauthLDAP` confirms a session opened with an LDAP connection with the directory password of its identity (the same entry ID), for [`POST /sessions/reauth`](../rest/resources/sessions/README.md); another method is `ErrNotAllowed`, and the account's password checks it.

### Sessions of the identity providers

The refresh token a connection gives is stored encrypted ([sealed](../sealed/README.md), `auth_identities.refresh_token`). `CheckSession`, at each [`GET /sessions/refresh`](../rest/resources/sessions/README.md#get-refresh--refresh-session), checks again a session of a connection: the connection must still sign in in the session's workspace, its identity must still be linked, and its refresh token, when it has one, must still work at the identity provider. SAML gives none: its sessions last until they expire. An LDAP session is checked with a lookup of the identity's email in the directory, with the service account: a user it no longer finds (disabled, removed, or filtered out), or finds under another ID, is `ErrSessionRevoked`. An `invalid_grant` answer (the user was disabled or signed out there) is `ErrSessionRevoked`, which ends the session; a provider that does not answer lets it go on. A new refresh token, when the provider rotates them, replaces the old one.

## Provider setup

The redirect URL to register at each provider is `<REST_PUBLIC_URL>/auth/<provider>/callback` (`GET /auth/providers` gives it, as `callback_url`). Then paste the credentials in the instance settings (category `auth`) and turn `methods.<provider>` on: it is refused while credentials are missing.

### Google

1. In the [Google Cloud console](https://console.cloud.google.com/), pick or create a project, then **APIs & Services → OAuth consent screen**: set it up (external), with the scopes `openid`, `email` and `profile`.
2. **APIs & Services → Credentials → Create credentials → OAuth client ID**, type **Web application**. Add the redirect URL under **Authorized redirect URIs**. Leave **Authorized JavaScript origins** empty: the sign-in runs on the server (redirect, then the code traded from the API), never from the browser with Google's JavaScript library, so no workspace address needs to be listed there (Google accepts no wildcard).
3. Paste the client ID in `google.client_id` and the client secret in `google.client_secret`.

### Apple

Needs a paid Apple Developer account. Apple does not accept `localhost` nor plain HTTP: the API must be served over HTTPS on a public domain.

1. In [Certificates, Identifiers & Profiles](https://developer.apple.com/account/resources/), **Identifiers → +**, type **App IDs**, then **App**: an App ID (for example `com.example.busypeople`) with the **Sign in with Apple** capability checked. It must exist before the Services ID, whose configuration needs it.
2. **Identifiers → +** again, type **Services IDs**: a new Services ID (for example `com.example.busypeople.signin`). The list of identifiers shows App IDs only by default: to find the Services ID again, switch the filter at its top right to **Services IDs**. Open it, turn **Sign in with Apple** on, **Configure**: pick the App ID as primary, add the API's host (without `https://`) under **Domains and Subdomains** and the redirect URL under **Return URLs**, then save.
3. **Keys**: a new key with **Sign in with Apple**, configured with the same App ID. Download the `.p8` file (only once) and note its **Key ID**.
4. Paste the Services ID in `apple.client_id`, the team ID (top right of the developer account) in `apple.team_id`, the Key ID in `apple.key_id` and the content of the `.p8` file in `apple.private_key`.

Apple gives the email only at the first sign-in to the instance, and a user may hide it behind a private relay address: such an address never finds an account, and the user links Apple from their profile first.

### Microsoft

1. In the [Microsoft Entra admin center](https://entra.microsoft.com/), **Applications → App registrations → New registration**. Supported account types: **Any Entra ID Tenant + Personal Microsoft accounts** (formerly "Accounts in any organizational directory and personal Microsoft accounts"). Not **Single tenant only**: the sign-in goes through Microsoft's `common` endpoint, which refuses single-tenant applications (`AADSTS50194`); a company that wants its own Entra ID only adds an OpenID Connect identity provider to its workspace instead ([connections](../connections/README.md)). Redirect URI: platform **Web**, the redirect URL.
2. **Certificates & secrets → New client secret**: copy its **Value** (shown once). It expires: renew it before then.
3. **Token configuration → Add optional claim**, token type **ID**: add `email` and `xms_edov`.
4. Paste the **Application (client) ID** in `microsoft.client_id` and the secret's value in `microsoft.client_secret`.

### LinkedIn

1. In [LinkedIn Developers](https://www.linkedin.com/developers/apps), create an app (it needs a LinkedIn Page).
2. **Products**: request **Sign In with LinkedIn using OpenID Connect**.
3. **Auth**: add the redirect URL under **Authorized redirect URLs for your app**.
4. Paste the client ID in `linkedin.client_id` and the primary client secret in `linkedin.client_secret`.

### GitHub

1. In GitHub, **Settings → Developer settings → OAuth Apps → New OAuth App** (or the same in an organization's settings). **Authorization callback URL**: the redirect URL.
2. **Generate a new client secret**.
3. Paste the client ID in `github.client_id` and the secret in `github.client_secret`.

## Settings

Instance settings, in the `auth` category:

| Key                        | Type   | Default | Description                                                                             |
|----------------------------|--------|---------|-----------------------------------------------------------------------------------------|
| `methods.<provider>`       | bool   | `false` | The instance offers the provider (public). Refused on while its credentials are missing |
| `<provider>.client_id`     | string | empty   | The client ID the provider gave (Apple: the Services ID)                                |
| `<provider>.client_secret` | string | empty   | The client secret (sensitive); not for Apple                                            |
| `apple.team_id`            | string | empty   | The Apple Developer team ID                                                             |
| `apple.key_id`             | string | empty   | The ID of the Sign in with Apple key                                                    |
| `apple.private_key`        | string | empty   | The Sign in with Apple key (`.p8`, PEM; sensitive, multi-line)                          |

Workspace settings, in the `auth` category of [workspacesettings](../workspacesettings/README.md#sign-in-settings):

| Key                       | Kind | Default | Description                                                                                                            |
|---------------------------|------|---------|------------------------------------------------------------------------------------------------------------------------|
| `auth.methods.password`   | bool | `true`  | Members sign in with their email and password (registered by [connections](../connections/README.md#password-sign-in)) |
| `auth.methods.<provider>` | bool | `true`  | Members can sign in with the provider. Reads as off, and cannot be turned on, while the instance does not offer it     |

A session opened with a method the workspace turns off is refused on its next request (`SignInMethodRevoked`, by the [workspace middleware](../rest/middlewares/workspace/README.md#sign-in-methods)).

## Handler

| Method                          | Description                                                                                                                              |
|---------------------------------|------------------------------------------------------------------------------------------------------------------------------------------|
| `Instance.Start`                | Starts a sign-in: the provider's address and the cookie binding it to the browser                                                        |
| `Instance.Callback`             | Ends it: the web app's callback in the workspace, with a code or an error                                                                |
| `Instance.Ticket`               | A one-time start URL for a signed-in user (`link`, `reauth`); `ErrNotAllowed` when not offered                                           |
| `Instance.TradeSignIn`          | Trades a code for its `SignedIn` (user, workspace, provider, MFA): links the identity on its first sign-in, activates an invited account |
| `Instance.TradeReauth`          | Trades a `reauth` code of a user                                                                                                         |
| `Instance.AppCode`              | An `app` or `app_reauth` code for the signed-in user of a browser, bound to the app's PKCE challenge and redirect (`ErrBadRedirect`)      |
| `Instance.TradeApp`             | Trades an `app` code and its PKCE verifier for its `SignedIn`, with the browser's `authenticated_at`                                     |
| `Instance.TradeAppReauth`       | Trades an `app_reauth` code and its PKCE verifier, for the app session's user and workspace, for the browser's `authenticated_at`        |
| `Instance.Identities`           | The identities linked to an account, with whether each can be removed                                                                    |
| `Instance.Unlink`               | Unlinks one (`ErrNoSuchIdentity`; `ErrLastMethod` for the last way to sign in of an account without password)                            |
| `Instance.Enabled`              | Whether the instance offers a provider                                                                                                   |
| `Instance.Allowed`              | Whether a workspace offers a provider                                                                                                    |
| `Instance.PasswordAllowed`      | Whether a workspace lets its members sign in with a password                                                                             |
| `Instance.WorkspaceProviders`   | The providers a workspace offers, in display order                                                                                       |
| `Instance.StartURL`             | Where the browser starts a sign-in with a provider in a workspace                                                                        |
| `Instance.Statuses`             | For each provider: offered, configured, and its redirect URL                                                                             |
| `Instance.CallbackURL`          | The redirect URL of a provider or a connection; a SAML connection's assertion consumer service                                           |
| `Instance.MethodName`           | The name of a session's method: the provider's or the connection's                                                                       |
| `Instance.WorkspaceConnections` | The workspace's identity providers its login page offers, with their start URLs                                                          |
| `Instance.CheckSession`         | Checks again a session of a connection at its refresh (`ErrSessionRevoked`)                                                              |
| `Instance.ConnectionMethodOf`   | The sign-in method of a connection, whatever its kind (`ErrNotAllowed` when there is none)                                               |
| `Instance.SAMLMetadata`         | The metadata of a SAML connection, for its identity provider (`ErrNotSAML`)                                                              |
| `Instance.SAMLMetadataURL`      | Where a SAML connection's metadata is served: its entity ID                                                                              |
| `Instance.LDAPSignIn`           | Signs a user in with their directory password (`ErrNoLDAP` when no LDAP connection signs the email in)                                   |
| `Instance.ReauthLDAP`           | Confirms the user of an LDAP session with their directory password                                                                       |
| `ConnectionMethod`              | The sign-in method of a connection of a kind, from its id                                                                                |

The provider endpoints are `DefaultEndpoints()`; tests point them to a fake identity provider (`testhelpers.FakeIDP`, which also serves a discovery document and refresh tokens). `testhelpers.FakeSAMLIdP` is a SAML identity provider answering signed (and encrypted) responses.

## Errors

| Error                     | Description                                                                                 |
|---------------------------|---------------------------------------------------------------------------------------------|
| `*FlowError`              | A sign-in that failed, with its code; `Redirect` shows it in the workspace when it is known |
| `ErrInvalidCode`          | Unknown, expired or used one-time code                                                      |
| `ErrNoSuchIdentity`       | The user has no such identity                                                               |
| `ErrLastMethod`           | Unlinking the last way to sign in of an account                                             |
| `ErrNotAllowed`           | The workspace does not offer the provider                                                   |
| `ErrNotConfigured`        | Turning a provider on without its credentials                                               |
| `ErrSessionRevoked`       | A session of a connection the identity provider or the workspace no longer lets in          |
| `ErrNotSAML`              | A connection that is not a SAML one                                                         |
| `ErrNoLDAP`               | No LDAP connection of the workspace signs the email in: it signs in with its password       |
| `ErrBadCredentials`       | A wrong email or directory password                                                         |
| `ErrTooManyAttempts`      | Too many LDAP sign-ins of an email, or from an address                                      |
| `ErrDirectoryUnavailable` | The directory could not be reached                                                          |

## Dependencies

| Dependency                                            | Description                                                                          |
|-------------------------------------------------------|--------------------------------------------------------------------------------------|
| [`Settings`](../settings/README.md)                   | The providers the instance offers, and their credentials                             |
| [`WorkspaceSettings`](../workspacesettings/README.md) | The methods a workspace allows, its allowed email domains                            |
| [`Workspaces`](../workspaces/README.md)               | The workspace signing in, and its address                                            |
| [`Users`](../users/README.md)                         | The accounts, found by email; activates an invited one                               |
| [`Auth`](../auth/README.md)                           | The activation tokens of invitations                                                 |
| [`Mailing`](../mailing/README.md)                     | The account activated mail, and the mails about the sign-in methods                  |
| [`Connections`](../connections/README.md)             | The workspaces' identity providers                                                   |
| [`Domains`](../domains/README.md)                     | The emails the identity providers can sign in                                        |
| `settings.SensitiveKey`                               | Encrypts the refresh tokens                                                          |
| [`db.Handler`](../db/README.md)                       | The linked identities (`auth_identities`)                                            |
| [`cachestore.Storer`](../cachestore/README.md)        | Sign-ins under way, tickets, one-time codes, the SAML assertions used, LDAP attempts |
| [`rest.Config`](../rest/README.md)                    | `REST_PUBLIC_URL`, for the start and redirect URLs                                   |
| `*zap.Logger`                                         | Structured logging                                                                   |

## fx integration

```go
fx.New(
    signin.Module,
    // ...
)
```
