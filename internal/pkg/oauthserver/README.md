# oauthserver

Serves the OAuth 2.1 endpoints of each workspace's [authorization server](../oauth/README.md). They speak OAuth (form posts, OAuth errors, redirects), not the REST API's JSON, so the API server serves them outside its pipeline ([`AddRawPrefix`, `AddRawMatch`](../rest/README.md)). `/oauth/requests`, `/oauth/grants` and `/oauth/clients` stay REST routes of the [oauth resource](../rest/resources/oauth/README.md).

## Endpoints

| Method | Path                                                           | Description                                                                                                                                             |
|--------|----------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------|
| GET    | `/.well-known/oauth-authorization-server/oauth/<slug>`         | The workspace's authorization server metadata (RFC 8414), with CIMD support                                                                             |
| GET    | `/.well-known/oauth-protected-resource/<resource path>/<slug>` | A registered resource's metadata (RFC 9728): `/.well-known/oauth-protected-resource/mcp/<slug>`                                                         |
| POST   | `/oauth/<slug>/register`                                       | Dynamic client registration (RFC 7591), 20 an hour per address                                                                                          |
| GET    | `/oauth/<slug>/authorize`                                      | Starts an authorization, and sends the browser to the consent page                                                                                      |
| POST   | `/oauth/<slug>/token`                                          | `authorization_code` and `refresh_token` grants, and `client_credentials` for [integrations](../integrations/README.md); client secret by Basic or form |

The issuer of a workspace is `<REST_PUBLIC_URL>/oauth/<slug>`. Every endpoint but `authorize` answers CORS requests from any origin (no cookie is used), preflights included. An unknown slug is `404`.

## Resources

The `resource` parameter (RFC 8707) is the URL of one of the workspace's [registered resources](../oauth/README.md#resources), `<REST_PUBLIC_URL><path>/<slug>`, with or without a trailing slash. Without it, `authorize` takes the only resource registered (and refuses when there are several); `token` checks it only when sent. Another URL is `invalid_target`.

`Handler.ResourceURL` and `Handler.ResourceMetadataURL` give a resource's URLs, for the resource's `WWW-Authenticate: Bearer resource_metadata="..."` challenge.

## Errors

At `authorize`, an unknown client or an unregistered redirect URI is told to the user on a plain page, never redirected to. Other errors go back to the client's redirect URI (`error`, `error_description`, `state`, `iss`). The client and its redirect URI are checked before the resource, so an invalid `resource` never redirects to an unchecked URI.

At `token` and `register`, errors are OAuth JSON: `401` `invalid_client` (with a Basic challenge when Basic was used), `429` `temporarily_unavailable`, `500` `server_error` (logged), `400` otherwise. Token responses are `Cache-Control: no-store`.

## Integrations

With `grant_type=client_credentials`, an [integration](../integrations/README.md) of the workspace gets an access token of an hour from its id (`client_id`) and secret (Basic or form): `access_token`, `token_type`, `expires_in` and `scope` (its manifest's scopes), never a refresh token. An unknown, removed or not set up integration, or a wrong secret, is `401` `invalid_client`; integrations turned off in the workspace is `400` `unauthorized_client`.

## Metrics

These endpoints are served before the REST router, so the [REST metrics](../rest/README.md#metrics) do not measure them: their requests are, in [metrics.go](metrics.go) (`bp_oauthserver_requests_...`).

| Metric  | Type    | Labels               | Description                                                                                                          |
|---------|---------|----------------------|----------------------------------------------------------------------------------------------------------------------|
| `total` | counter | `endpoint`, `status` | Requests, by endpoint (`metadata`, `resource_metadata`, `authorize`, `token`, `register`, `unknown`) and HTTP status |

## Dependencies

| Dependency                                     | Description                                          |
|------------------------------------------------|------------------------------------------------------|
| [`OAuth`](../oauth/README.md)                  | Clients, authorizations and tokens                   |
| [`Integrations`](../integrations/README.md)    | Tokens of the integrations (client credentials)      |
| [`Workspaces`](../workspaces/README.md)        | The workspace of a slug                              |
| [`cachestore.Storer`](../cachestore/README.md) | Registration rate limit                              |
| [`rest.Config`](../rest/README.md)             | `REST_PUBLIC_URL`, the base of issuers and resources |
| `*zap.Logger`                                  | Structured logging                                   |
