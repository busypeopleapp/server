# realtime (REST resource)

Serves the [realtime](../../../realtime/README.md) WebSocket, its tickets and presence.

## Endpoints

| Method | Path                 | Auth                                                                           | Status | Description                             |
|--------|----------------------|--------------------------------------------------------------------------------|--------|-----------------------------------------|
| POST   | `/realtime/tickets`  | [`AuthenticatedUser`](../../middlewares/auth/README.md), any integration token | `201`  | Create a ticket to open the socket      |
| GET    | `/realtime`          | `ticket` query parameter (`last_event_id` for an integration)                  | `101`  | Open the WebSocket                      |
| PUT    | `/realtime/presence` | [`AuthenticatedUser`](../../middlewares/auth/README.md)                        | `204`  | Set my status (`online`, `away`, `dnd`) |
| GET    | `/realtime/presence` | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md)          | `200`  | Presence of workspace members           |

## GET /realtime

Registered with `rest.Server.AddRawRoute`, outside the typed pipeline: it is not in the OpenAPI specs. The `ticket` query parameter, from `POST /realtime/tickets`, authenticates it (single use, 30 s); an invalid ticket is a `401` and, for a browser's ticket, an Origin that is not an allowed CORS origin a `403`, both before the upgrade (see [Native apps](#native-apps)). Frames, close codes and timings are described in the [realtime package](../../../realtime/README.md).

## Native apps

The desktop, mobile and command line apps open the socket from their own process, not from a page: they send no browser Origin. `POST /realtime/tickets` records in the ticket whether the session is a native client's, from the client kind it declared in `X-BusyPeople-Client` at sign-in (`cli`, `desktop`, `android`, `iphone`, `ipad`: `auth.ClientKind.Native`, the one list of them, in the [auth](../../../auth/README.md) package). `GET /realtime` skips the Origin check for these tickets, whatever Origin they send, none included. A `web` or `unknown` session's ticket is checked as before.

Skipping the check is safe. It guards against cross-site WebSocket hijacking: a page of another site opening the socket with the browser's credentials. Here the credential is the ticket itself, which comes from an authenticated `POST` with a Bearer token, is single use and is valid 30 s. A page of another site cannot get one without the token, which it does not have. The client kind is declared by the client, so a client may claim a native kind: that only lets it skip a check that protects a browser from other sites, not reach a socket without its own token.

No session records that it was opened through the apps' sign-in flow (`/app/authorize`, `POST /sessions/app`, the code traded at `POST /sessions` with its PKCE verifier), and none is needed. Such a marker would prove the token was handed to an app's redirect, but it would not make the socket safer: what protects it is that only the token's holder can get a ticket, which the marker does not change, and a script holding a web session's token already passes the check from the allowed origin.

A ticket of a server from before the flag (`<user>:<session>`) reads as a browser's, so while a deploy rolls, the worst case is today's check.

## Integrations

`POST /realtime/tickets` is open to every integration token ([`route.WithAnyIntegration`](../../route/README.md#integration-scopes)), whatever its scopes: the socket only carries the events the integration already receives. With an integration's token, the ticket opens a socket for the integration, not a session, and counts as one API call against its rate limit.

`GET /realtime` with an integration's ticket:

- skips the Origin check: the ticket comes from the integration's token, which a browser never holds on its own, and integrations run as services that send no Origin;
- takes an optional `last_event_id` query parameter, the id of the last event the integration got (from a webhook or the socket), to catch up from; a value that is not an event id (UUIDv7) is a `400` before the ticket is used. A member's socket ignores it.

The socket receives the integration's events only; see [Integration sockets](../../../realtime/README.md#integration-sockets).

## GET /realtime/presence

Takes `user` query parameters (1 to 100). Users that are not members of the session workspace are left out of the answer.

A member connected but idle on every device (see [Away on their own](../../../realtime/README.md#presence)) is `away` with `auto: true`; a status they chose has no `auto`.

## Errors

With realtime disabled (no cache store), `POST /realtime/tickets`, `GET /realtime` and `PUT /realtime/presence` answer `501` (`NoRealtime`); `GET /realtime/presence` reads everyone as offline.

## Dependencies

| Dependency                                          | Description                   |
|-----------------------------------------------------|-------------------------------|
| [`Realtime`](../../../realtime/README.md)           | Tickets, sockets, presence    |
| [`Workspaces`](../../../workspaces/README.md)       | Membership check for presence |
| [`OriginChecker`](../../middlewares/cors/README.md) | Allowed origins of the socket |
