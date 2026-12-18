# resources/oauth

REST endpoints of the [OAuth authorization server](../../../oauth/README.md) for the web app: the consent page of an app's authorization request, the caller's connected apps (their grants) in the session workspace (`x-busypeople-workspace`), with the history of their calls, and the apps' logos. The OAuth protocol endpoints themselves are served by [oauthserver](../../../oauthserver/README.md).

## Endpoints

| Method | Path                       | Auth                                                                  | Status | Description                                                                                       |
|--------|----------------------------|-----------------------------------------------------------------------|--------|---------------------------------------------------------------------------------------------------|
| GET    | `/oauth/requests/{id}`     | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | A pending authorization request (10 minutes), with its client, resource, scopes and availability  |
| POST   | `/oauth/requests/{id}`     | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Approve (`approve`, optional `scopes`) or deny it, once; answers `{redirect_url}` for the browser |
| GET    | `/oauth/grants`            | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | The caller's grants, newest first, each with its client, resource, scopes and `calls_30d`         |
| DELETE | `/oauth/grants/{id}`       | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `204`  | Revoke a grant: the app loses access at once; its calls stay until the retention ends             |
| GET    | `/oauth/grants/{id}/calls` | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | A grant's calls, newest first, paginated (`Range`): tool, outcome, error, target and duration     |
| GET    | `/oauth/clients/{id}/logo` | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md)          | `200`  | An app's logo, public (an `<img>` sends no credentials); optional `size` 64, 128 or 256           |

A request of another workspace is `403`, an unknown or expired one `404`, one already answered `409`. Approving while the resource is unavailable (its plan feature or workspace setting off) is `403`; the `GET` tells it beforehand with `available` and `unavailable_reason` (`plan` or `disabled`). Approved scopes are among those asked, with the resource's base scope (`mcp:read`); left out, every scope asked is approved.

`redirect_host` is the host the browser goes back to, or the scheme of an app's own (`cursor`). A grant or its calls of another user, or of another workspace, is `404`.

## Logos

The `client.logo_uri` of a request or a grant is never the URL the app registered: it is `<REST_PUBLIC_URL>/oauth/clients/<client id>/logo?v=<hash>`, the copy the [authorization server](../../../oauth/README.md#logos) keeps of the app's logo (or of its site's favicon), or `null` when it has none usable. `v` changes with the logo, so the URL stays the same while the logo does.

The logo route answers a PNG of at most 256 px (`size` scales it down), with `Cache-Control: public, max-age=86400`, an `ETag` (`304` on a matching `If-None-Match`), `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox` and `Cross-Origin-Resource-Policy: cross-origin`. A client without a usable logo, or unknown, is `404`.

## Dependencies

| Dependency                          | Description                        |
|-------------------------------------|------------------------------------|
| [`OAuth`](../../../oauth/README.md) | Requests, grants, calls and logos  |
| [`rest.Config`](../../README.md)    | `REST_PUBLIC_URL`, for logo URLs   |
| `*zap.Logger`                       | Structured logging                 |
| [`rest.Server`](../../README.md)    | HTTP server for route registration |
