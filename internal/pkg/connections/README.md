# connections

A workspace's own identity providers (enterprise connections, single sign-on): OpenID Connect, SAML 2.0 and LDAP directories. It keeps their configuration, encrypted, tells which ones can sign in, and whether the workspace still lets its members use a password. The sign-in itself is in [signin](../signin/README.md); the routes are in [workspaces](../rest/resources/workspaces/README.md#identity-providers) and [signin](../rest/resources/signin/README.md).

## Overview

A workspace admin adds a connection ([`POST /workspaces/connections`](../rest/resources/workspaces/README.md#identity-providers)), registers it at the identity provider (an OpenID Connect `callback_url`; for SAML, the connection's metadata; nothing for LDAP), then turns it on. Members then sign in from the workspace's login page, which lists the connections that can sign in (`sign_in.connections` of `GET /workspaces/by_slug/{slug}`); an LDAP connection signs in from the login page's email and password form instead.

A connection signs in only the accounts whose email is on a domain the workspace [verified](../domains/README.md), and only while the domain is not suspended: a connection can never take over an account of another domain. A first sign-in links the identity to the account of that email; the identity is then found by its subject at the provider (`auth_identities`, provider `oidc:<connection>`, `saml:<connection>` or `ldap:<connection>`, `connection` set). Removing the connection removes its identities.

A connection can sign in (`Usable`, `MethodAllowed`) when:

| Condition                                                                                    | Otherwise                      |
|----------------------------------------------------------------------------------------------|--------------------------------|
| Its switch is on (`enabled`)                                                                 | It is not offered              |
| The workspace's plan includes `sso` (`PlanFeature`)                                          | Unavailable, reason `plan`     |
| The instance allows its kind (`auth.methods.oidc`, `auth.methods.saml`, `auth.methods.ldap`) | Unavailable, reason `instance` |

Turning a connection on while its plan or the instance does not allow it is refused (`ErrNotInPlan`, `ErrOffOnInstance`). The sessions opened with a connection (method `oidc:<connection>`, `saml:<connection>` or `ldap:<connection>`) are refused by the [workspace middleware](../rest/middlewares/workspace/README.md) from their next request once it can no longer sign in. Those of an OpenID Connect connection are also checked again with the identity provider at their refresh ([signin](../signin/README.md#sessions-of-the-identity-providers)); those of an LDAP connection with a lookup of the user in the directory; SAML has no such check, so its sessions last until they expire.

## Configuration of an OpenID Connect connection

| Field           | Description                                                                                                                                                                  |
|-----------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `issuer`        | The issuer URL, HTTPS (plain HTTP on a loopback address only); its discovery document is read when it changes or when the connection is turned on (`ErrDiscovery` otherwise) |
| `client_id`     | The client registered at the identity provider                                                                                                                               |
| `client_secret` | Its secret, never returned; empty on a change keeps the current one                                                                                                          |
| `email_claim`   | The ID token claim holding the email, `email` by default                                                                                                                     |

The configuration is stored as JSON encrypted with [sealed](../sealed/README.md) (`workspace_sso_connections.config`). The sign-in asks for `openid email profile` and a refresh token (`offline_access`, and `access_type=offline` for Google), with PKCE and a nonce. An `amr` claim with `mfa`, `otp`, `hwk`, `swk` or `sms` counts as a second factor.

### Setting up an identity provider

The redirect URL to register is the connection's `callback_url`: `<REST_PUBLIC_URL>/auth/sso/<connection id>/callback`.

| Provider           | Issuer                                                                 | Where to register the application                                                                                                                                                |
|--------------------|------------------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Microsoft Entra ID | `https://login.microsoftonline.com/<tenant id>/v2.0`                   | Entra admin center, App registrations, New registration: Web redirect URI; Certificates & secrets, New client secret                                                             |
| Okta               | `https://<your domain>.okta.com` (or an authorization server's issuer) | Admin console, Applications, Create App Integration: OIDC, Web Application; sign-in redirect URI                                                                                 |
| Google Workspace   | `https://accounts.google.com`                                          | Google Cloud console, APIs & Services, Credentials, OAuth client ID: Web application; authorized redirect URI. Set the consent screen to Internal to keep it to the organization |
| Keycloak           | `https://<host>/realms/<realm>`                                        | Realm, Clients, Create client: OpenID Connect, Client authentication on; valid redirect URI                                                                                      |

With Entra ID, the `email` claim is optional: add it as an optional claim of the ID token, or use `preferred_username` (the user principal name) as `email_claim` when it is the email.

## Configuration of a SAML connection

| Field               | Description                                                                                                                                                                                                                                                            |
|---------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `metadata_url`      | The URL of the identity provider's metadata, HTTPS (plain HTTP on a loopback address only), a query allowed; read when it changes or when the connection is turned on (`ErrMetadata` otherwise), then again every hour at sign-in, so that its certificates can rotate |
| `metadata_xml`      | The identity provider's metadata, given whole instead of `metadata_url` (256 KiB at most)                                                                                                                                                                              |
| `email_attribute`   | The assertion attribute holding the email, by name or friendly name; empty looks for `email`, `mail`, `http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress` and `urn:oid:0.9.2342.19200300.100.1.3`, then a NameID that is an email                     |
| `sp_key`, `sp_cert` | The connection's own RSA key and self-signed certificate, created with it, valid 20 years, never changed nor returned                                                                                                                                                  |

One of `metadata_url` and `metadata_xml` is required. The metadata must describe an identity provider with a single sign-on service on the HTTP-Redirect binding and a signing certificate (`ParseSAMLMetadata`).

The connection's key pair signs its authentication requests (RSA-SHA256) and decrypts encrypted assertions (ADFS encrypts them by default). Its metadata, served at `<REST_PUBLIC_URL>/auth/saml/<connection id>/metadata`, gives the identity provider everything: the entity ID (that same URL), the assertion consumer service (`<REST_PUBLIC_URL>/auth/saml/<connection id>/acs`, HTTP-POST binding, the connection's `callback_url`) and the certificate. The sign-in itself is in [signin](../signin/README.md#saml-connections).

### Setting up a SAML identity provider

The identity provider needs the connection's entity ID and ACS URL, or imports its metadata URL. It must send a persistent (or email) NameID, never a transient one, and the email.

| Provider           | Where to register the application                                                                                                                                                                                                                                       | Metadata to give the connection                                                                                                                           |
|--------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------|
| ADFS               | AD FS management, Relying Party Trusts, Add Relying Party Trust: Claims aware, import data from the connection's metadata URL; claim issuance policy: send the E-Mail-Addresses LDAP attribute as E-Mail Address, and transform it into a Name ID (Email or Persistent) | `https://<adfs host>/FederationMetadata/2007-06/FederationMetadata.xml`                                                                                   |
| Microsoft Entra ID | Entra admin center, Enterprise applications, New application, Create your own application (non-gallery), Single sign-on, SAML: upload the connection's metadata, or set the Identifier (entity ID) and Reply URL (ACS URL)                                              | The App Federation Metadata Url, `https://login.microsoftonline.com/<tenant id>/federationmetadata/2007-06/federationmetadata.xml?appid=<application id>` |
| Okta               | Admin console, Applications, Create App Integration: SAML 2.0; Single sign-on URL (ACS URL), Audience URI (entity ID), Name ID format EmailAddress or Persistent; attribute statement `email` = `user.email`                                                            | The application's Metadata URL, on its Sign On tab                                                                                                        |
| Google Workspace   | Admin console, Apps, Web and mobile apps, Add custom SAML app: ACS URL and Entity ID, Name ID format EMAIL (Primary email)                                                                                                                                              | Download the IdP metadata and give it whole (`metadata_xml`)                                                                                              |
| Keycloak           | Realm, Clients, Import client: the connection's metadata URL (or Create client: SAML, Client ID = entity ID, valid redirect URI = ACS URL); Name ID format email or persistent, with a mapper sending `email`                                                           | `https://<host>/realms/<realm>/protocol/saml/descriptor`                                                                                                  |

Entra ID sends the authentication methods (`http://schemas.microsoft.com/claims/authnmethodsreferences`) and ADFS the authentication context: `multipleauthn` there, like the SAML classes `MobileTwoFactorContract`, `MobileTwoFactorUnregistered`, `TimeSyncToken` and the REFEDS MFA profile, counts as a second factor.

## Configuration of an LDAP connection

| Field             | Description                                                                                                                                       |
|-------------------|---------------------------------------------------------------------------------------------------------------------------------------------------|
| `url`             | The directory, `ldaps://host[:port]` (TLS from the start), or `ldap://host[:port]` with `start_tls`; no path, query nor credentials               |
| `start_tls`       | Upgrades an `ldap://` connection with StartTLS: required for `ldap://`, refused for `ldaps://`. Plain LDAP is never used                          |
| `ca_cert`         | PEM certificates that sign the directory's, for a private CA; the system's otherwise. The certificate must match the URL's host, TLS 1.2 at least |
| `bind_dn`         | The DN of the service account that searches the directory                                                                                         |
| `bind_password`   | Its password, never returned; empty on a change keeps the current one                                                                             |
| `base_dn`         | Where the users are searched, the whole subtree                                                                                                   |
| `user_filter`     | The search filter of a user, `{email}` standing for the typed email (escaped); `(mail={email})` by default                                        |
| `email_attribute` | The attribute holding the user's email, `mail` by default; the typed email when the entry has none                                                |

The directory is checked (`Directory.Check`: TLS, the service account's bind, the base DN) when the connection is added, when its directory settings change, or when it is turned on: `ErrDirectoryUnreachable` (`*ConfigError` on `ldap.url`), `ErrDirectoryBind` (on `ldap.bind_dn`) or `ErrDirectoryBaseDN` (on `ldap.base_dn`) otherwise. The directory must be reachable from the server, which connects to it at each sign-in and at each refresh of its sessions; `TestLDAP` checks it again, and looks a user up, for the admin's test action.

A sign-in searches the user with the service account (the filter must match one entry only, `ErrDirectoryNoUser` otherwise), then binds as that user with the typed password (`ErrDirectoryBadPassword` when refused; an empty password is refused before the directory, which would take it as an anonymous bind). The password is never stored nor logged. The identity's subject is the entry's stable ID, the first found of `objectGUID` (Active Directory, `objectGUID:<hex>`), `entryUUID` (OpenLDAP), `nsUniqueId` (389 DS) and `ipaUniqueID` (FreeIPA), as `<attribute>:<value>`, else its DN. Each operation has ten seconds.

### Setting up a directory

| Directory        | `url`                                                      | `user_filter`                                                                                                                                                                                            | `email_attribute` |
|------------------|------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-------------------|
| Active Directory | `ldaps://<domain controller>:636`                          | `(&(objectCategory=person)(objectClass=user)(mail={email})(!(userAccountControl:1.2.840.113556.1.4.803:=2)))`, which leaves disabled accounts out; `userPrincipalName={email}` when the UPN is the email | `mail`            |
| OpenLDAP, 389 DS | `ldaps://<host>:636`, or `ldap://<host>:389` with StartTLS | `(&(objectClass=inetOrgPerson)(mail={email}))`                                                                                                                                                           | `mail`            |
| FreeIPA          | `ldaps://<host>:636`                                       | `(&(objectClass=person)(mail={email}))`, `base_dn` `cn=users,cn=accounts,dc=...`                                                                                                                         | `mail`            |

The service account needs only to read the users under `base_dn`; on Active Directory, a plain domain user can.

## Password sign-in

The workspace setting `auth.methods.password` (`WorkspacePassword`, registered here) lets members sign in with their password. A workspace admin can turn it off only from a session opened with one of the workspace's connections that can still sign in (`PasswordOffRefused` otherwise): they proved it works. Off, it reads as on again while none of the workspace's connections can sign in (`PasswordAllowed`), so that nobody is locked out when a connection is turned off, removed, or loses its plan.

## Handler

| Method                      | Description                                                                                             |
|-----------------------------|---------------------------------------------------------------------------------------------------------|
| `Instance.List`             | The connections of a workspace, oldest first                                                            |
| `Instance.Get`              | A connection of a workspace (`ErrNoSuchConnection`)                                                     |
| `Instance.GetByID`          | A connection, whatever its workspace                                                                    |
| `Instance.Create`           | Adds a connection (at most `MaxConnections`, 10)                                                        |
| `Instance.Update`           | Changes a connection                                                                                    |
| `Instance.Delete`           | Removes a connection and its identities                                                                 |
| `Instance.Unavailable`      | Why a workspace cannot use a kind of connection: `plan`, `instance`, or empty                           |
| `Instance.Usable`           | The connections members can sign in with                                                                |
| `Instance.MethodAllowed`    | Whether the sessions of a method (`oidc:<id>`, `saml:<id>`, `ldap:<id>`) still work in a workspace      |
| `Instance.TestLDAP`         | Checks an LDAP connection's directory, and looks up an email when given (`ErrNotLDAP` for another kind) |
| `Instance.AuthenticateLDAP` | Checks a user's password at an LDAP connection's directory                                              |
| `Instance.FindLDAP`         | Looks a user up in an LDAP connection's directory                                                       |
| `Instance.PasswordAllowed`  | Whether a workspace lets its members sign in with their password                                        |
| `Method`, `ParseMethod`     | The sign-in method of a connection, `oidc:<id>`, `saml:<id>` or `ldap:<id>`, and back                   |
| `HTTPDiscoverer`            | Reads an issuer's discovery document, or SAML metadata, ten seconds at most                             |
| `FetchSAMLMetadata`         | Reads SAML metadata at a URL, 256 KiB at most                                                           |
| `ParseSAMLMetadata`         | Reads an identity provider's SAML metadata, which it checks                                             |
| `SAMLConfig.KeyPair`        | A SAML connection's key and certificate                                                                 |
| `LDAPDirectory`             | Talks to LDAP directories over TLS (`NewLDAPDirectory`)                                                 |

`Create`, `Update` and `Delete` record the admin's change in the admin log: subject `workspace_sso_connection`, metadata `workspace`, `kind`, `name`, `enabled`, then `issuer` and `client_id` (OpenID Connect) `metadata_url` (SAML), or `url`, `bind_dn` and `base_dn` (LDAP), never a secret, password or key.

## Errors

| Error                     | Description                                                                                                                                                                             |
|---------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `ErrInvalidConfig`        | A missing or invalid field; the `*ConfigError` names it (`kind`, `name`, `oidc.issuer`, `saml.metadata_url`, `ldap.url`, ...), or `oidc`/`saml`/`ldap` for another kind's configuration |
| `ErrDiscovery`            | The issuer's discovery document could not be read (`*ConfigError` on `oidc.issuer`)                                                                                                     |
| `ErrMetadata`             | The SAML metadata could not be read or is not an identity provider's (`*ConfigError` on `saml.metadata_url` or `saml.metadata_xml`)                                                     |
| `ErrDirectoryUnreachable` | The directory could not be reached over TLS (`*ConfigError` on `ldap.url`)                                                                                                              |
| `ErrDirectoryBind`        | The directory refused the service account (`*ConfigError` on `ldap.bind_dn`)                                                                                                            |
| `ErrDirectoryBaseDN`      | The directory has no such base DN (`*ConfigError` on `ldap.base_dn`)                                                                                                                    |
| `ErrDirectoryNoUser`      | No user, or several, matches the email in the directory                                                                                                                                 |
| `ErrDirectoryBadPassword` | The directory refused the user's password                                                                                                                                               |
| `ErrNotLDAP`              | Not an LDAP connection                                                                                                                                                                  |
| `ErrNoSuchConnection`     | Not a connection of the workspace                                                                                                                                                       |
| `ErrTooManyConnections`   | The workspace has `MaxConnections` connections                                                                                                                                          |
| `ErrNotInPlan`            | Turning one on while the plan does not include `sso`                                                                                                                                    |
| `ErrOffOnInstance`        | Turning one on while the instance turned its kind off                                                                                                                                   |

## Settings

| Setting                 | Scope        | Default | Description                                                                     |
|-------------------------|--------------|---------|---------------------------------------------------------------------------------|
| `auth.methods.oidc`     | Instance     | on      | Workspace admins can connect their own OpenID Connect identity provider         |
| `auth.methods.saml`     | Instance     | on      | Workspace admins can connect their own SAML 2.0 identity provider               |
| `auth.methods.ldap`     | Instance     | on      | Workspace admins can connect their own LDAP directory                           |
| `auth.methods.password` | Workspace    | on      | Members sign in with their password (see [Password sign-in](#password-sign-in)) |
| `sso`                   | Plan feature | -       | The workspace's plan includes single sign-on                                    |

## Dependencies

| Dependency                                            | Description                                                           |
|-------------------------------------------------------|-----------------------------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)                 | Records the changes of the connections                                |
| [`Settings`](../settings/README.md)                   | The instance switch of each kind                                      |
| [`WorkspaceSettings`](../workspacesettings/README.md) | The workspace's password switch                                       |
| [`Plans`](../plans/README.md)                         | Whether the plan includes `sso`                                       |
| `Discoverer`                                          | Checks an issuer or reads SAML metadata when saved (`HTTPDiscoverer`) |
| `Directory`                                           | Checks LDAP directories and their users (`LDAPDirectory`)             |
| [`db.Handler`](../db/README.md)                       | The connections (`workspace_sso_connections`)                         |
| `settings.SensitiveKey`                               | Encrypts their configuration                                          |
| `*zap.Logger`                                         | Structured logging                                                    |

## fx integration

The workspace middleware and the sign-ins need it, so it belongs to the API server's modules:

```go
fx.New(
    connections.Module,
    // ...
)
```
