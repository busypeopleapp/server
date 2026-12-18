# oauth

The OAuth 2.1 authorization server of the workspaces' protected resources. Members connect apps to a workspace (AI assistants to its [MCP server](../mcp/README.md) first), each with their own approval, and see or revoke them later. This package holds the clients, the authorization requests, the grants and their tokens, and the history of the calls made with them. [oauthserver](../oauthserver/README.md) serves the OAuth endpoints, and the [oauth resource](../rest/resources/oauth/README.md) gives the web app the consent page and the connected apps.

Each workspace has its own authorization server, its issuer `<REST_PUBLIC_URL>/oauth/<slug>`. A grant, and every token, is for one user, one workspace, one client and one resource.

## Resources

A protected resource registers itself from its `init()` with `RegisterResource(ResourceSpec)`:

| Field     | Description                                                                                                                                                               |
|-----------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Name`    | What grants, tokens and calls store: `mcp`                                                                                                                                |
| `Path`    | Where it is served, before the slug: `/mcp`, so the resource URL (RFC 8707) is `<REST_PUBLIC_URL>/mcp/<slug>`                                                             |
| `Scopes`  | Its scopes. The first is the base scope, always granted (`mcp:read`, then `mcp:write`)                                                                                    |
| `Needs`   | Optional: the scopes granted only along with another one (`mcp:invite` needs `mcp:write`). Asked or approved without it, they are left out or refused (`ErrInvalidScope`) |
| `Feature` | Optional [plan feature](../plans/README.md) the workspace's plan needs                                                                                                    |
| `Setting` | Optional bool [workspace setting](../workspacesettings/README.md) the workspace's admins turn on                                                                          |

A name, path or scope registered twice, a path under `/oauth` or `/.well-known`, or scopes that are not `<resource>:<name>` panic at start-up. The server metadata advertises the scopes of every resource.

A resource is available in a workspace when its plan has the feature and its setting is on (`Availability`, `RequireAvailable`). Availability is checked at consent, at each token issued or refreshed, and by the resource at each call. When it is off, requests are refused (`403` at consent, `invalid_grant` at the token endpoint) and the grants are kept.

## Flow

1. The client finds the authorization server: the resource answers `401` with a `WWW-Authenticate` pointing to its metadata (RFC 9728), which names the workspace's issuer, and then its metadata (RFC 8414).
2. It registers (RFC 7591), or uses the URL of its Client ID Metadata Document as `client_id`.
3. `Authorize` checks the client, its redirect URI, PKCE (S256 only), the resource and the scopes. It keeps the request in the cache for 10 minutes and sends the browser to the consent page, `https://<slug>.<app domain>/consent?request=<id>`, where the web app's session lives.
4. The user approves (possibly with fewer scopes, never without the base scope) or denies, once (`Answer`). The browser goes back to the client with a code (5 minutes, single use), its `state` and `iss` (RFC 9207), or with `error=access_denied`.
5. `Exchange` trades the code for tokens. The client, redirect URI, workspace, PKCE verifier and resource must be those of the authorization; the resource must still be available, the user still an active member and the workspace not [locked](../workspaces/README.md#states) (`ErrUnavailable`). It creates the grant, or replaces the scopes of the one the client has.
6. `Refresh` trades a refresh token for a new pair, optionally with narrower scopes. A refresh token is used once: using it again revokes the grant (RFC 9700), since it may have been stolen. The same checks as `Exchange` apply: a locked workspace gets no new token.
7. The resource calls `Authenticate(resource, token)` on each request: a token of another resource is invalid.

## Clients

| Kind                    | `client_id`              | Kept                                                               |
|-------------------------|--------------------------|--------------------------------------------------------------------|
| Dynamically registered  | Random, from `/register` | Until a day goes by without any grant of it                        |
| Client ID Metadata Doc. | The document's https URL | Fetched when unknown, and again once a day old; public (PKCE only) |

Registration accepts `token_endpoint_auth_method` `none` (the default), `client_secret_post` or `client_secret_basic`; a confidential client gets its secret once, stored as SHA-256. Redirect URIs are https, loopback http (any port at authorization, RFC 8252) or an app's own scheme (`cursor://...`), never `javascript:` and the like, nor with a fragment. `grant_types` and `response_types` may list others, which are left out (RFC 7591), but must include `authorization_code` and `code` when given: a client gets the authorization code and refresh token grants.

A metadata document is fetched by `HTTPFetcher`: https only, public addresses only (checked on the address dialed, after name resolution, so a name cannot point at the server's network), no redirect, 5 seconds, 64 KiB. `NewLocalHTTPFetcher` gives one for development only, reading http too, from any address: [integrations](../integrations/README.md#local-integrations) use it when the instance allows local integrations.

## Logos

The web app never loads a client's `logo_uri` from the client's host: its CSP would block it, and the host would learn who opened the consent page. The server keeps a copy of each client's logo in `oauth_client_logos`, which the [oauth resource](../rest/resources/oauth/README.md) serves at `/oauth/clients/<id>/logo`.

| Step     | What happens                                                                                                                                                                                                                        |
|----------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Source   | The registered `logo_uri` (dynamic registration or metadata document); without one, the favicon of `client_uri`'s host: `/favicon.ico`, else the largest `<link rel="icon">` (or `apple-touch-icon`) of its home page, SVG left out |
| When     | Queued after a registration or a metadata document fetch, and when `Request` or `Grants` show a client whose logo is due: never fetched, its `logo_uri`/`client_uri` changed, or last fetched (worked or not) a day ago             |
| Fetching | Two background workers (`RefreshLogo`, 30 seconds per logo), so a slow host never slows registration nor the consent page; the queue holds 64 clients, more are queued again when next shown                                        |
| Safety   | `HTTPFetcher.FetchAsset`: https only, at most 3 redirects and only to https, public addresses only on every hop, 5 seconds, reading at most 256 KiB (an image past it is refused)                                                   |
| Formats  | PNG, JPEG, WebP, GIF (first frame) and ICO (PNG entries, or 24/32-bit bitmaps with their AND mask), detected from the bytes; SVG and anything else refused                                                                          |
| Kept     | Re-encoded as a PNG of at most 256 px (`NormalizeLogo`), with its SHA-256; `ClientLogo` scales it down to 64 or 128 px on demand (`ScaleLogo`)                                                                                      |
| Failures | Logged at debug level, without the body. A failed fetch keeps the logo the client had, and waits a day before trying again; a client with neither URI loses its logo                                                                |

`Request` and `Grants` give each client the hash of its logo (`Client.LogoHash`, empty without a usable one), from which the resource builds a URL that changes with the logo. A client's logo goes with it, when the cleaner deletes it. `ClientByID` gives a client with its logo's hash, and `LogoHashes` the hashes of several clients' logos at once (for the marks of the content written with AI apps, see [viaapprest](../rest/viaapprest/README.md)).

## Calls

A resource records each call with `RecordCall`: tool, outcome (`ok`, `error`, `denied`, `rate_limited`), error message, target (type, id, label) and duration. Never its arguments nor its results. Calls outlive their grant, until the retention cleaner deletes them. `Grants` gives each grant its calls of the last 30 days; `Calls` pages a grant's calls.

## Cleaner

Every hour, the cleaner deletes the calls older than the retention, the expired tokens, and the clients without grant registered or fetched more than a day ago (with their logos).

## Settings

| Instance setting (`oauth` category) | Default | Range              |
|-------------------------------------|---------|--------------------|
| `oauth.access_token_lifetime`       | 1 hour  | 5 minutes to 24 h  |
| `oauth.refresh_token_lifetime`      | 30 days | 1 hour to 365 days |
| `oauth.calls_retention_days`        | 90      | 1 to 3650          |

## Metrics

In [metrics.go](metrics.go) (`bp_oauth_server_...`):

| Metric                     | Type    | Labels       | Description                                                 |
|----------------------------|---------|--------------|-------------------------------------------------------------|
| `clients_registered_total` | counter |              | Clients registered dynamically                              |
| `authorizations_total`     | counter | `result`     | Authorization requests: `started`, `approved` or `denied`   |
| `tokens_issued_total`      | counter | `grant_type` | Token pairs issued: `authorization_code` or `refresh_token` |
| `refresh_reuses_total`     | counter |              | Refresh tokens used twice, which revoked their grant        |
| `grants_revoked_total`     | counter |              | Grants revoked by their user                                |
| `cleaned_total`            | counter | `kind`       | Rows deleted by the cleaner: `calls`, `tokens` or `clients` |

## Testing locally

Clients that run on your machine reach a server on localhost: Claude Code (`claude mcp add --transport http busypeople http://localhost:8000/mcp/<slug>`), Cursor, or the MCP Inspector (`npx @modelcontextprotocol/inspector`). The consent page must be served by the web app at `https://<slug>.<APP_DOMAIN>`.

Hosted clients (claude.ai, ChatGPT) call the server from the internet, and fetch nothing on a private address. Expose the API through a tunnel (`cloudflared tunnel --url http://localhost:8000`, ngrok) and set `REST_PUBLIC_URL` to the tunnel's https URL: the issuer, the resource URL and the metadata are built from it, and must match what the client was given.

## Dependencies

| Dependency                                            | Description                                         |
|-------------------------------------------------------|-----------------------------------------------------|
| [`Plans`](../plans/README.md)                         | The workspace's entitlements, for resource features |
| [`Settings`](../settings/README.md)                   | Token lifetimes and calls retention                 |
| [`Users`](../users/README.md)                         | Whether the user is still active                    |
| [`Workspaces`](../workspaces/README.md)               | Membership, and the consent page link               |
| [`WorkspaceSettings`](../workspacesettings/README.md) | Whether a resource is turned on                     |
| `Fetcher`                                             | Metadata documents and logos (`HTTPFetcher`)        |
| [`cachestore.Storer`](../cachestore/README.md)        | Authorization requests and codes                    |
| [`db.Handler`](../db/README.md)                       | Clients and their logos, grants, tokens and calls   |
| `*zap.Logger`                                         | Structured logging                                  |
