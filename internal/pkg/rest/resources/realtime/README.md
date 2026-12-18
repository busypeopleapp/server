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

Registered with `rest.Server.AddRawRoute`, outside the typed pipeline: it is not in the OpenAPI specs. The `ticket` query parameter, from `POST /realtime/tickets`, authenticates it (single use, 30 s); an invalid ticket is a `401` and an Origin that is not an allowed CORS origin a `403`, both before the upgrade. Frames, close codes and timings are described in the [realtime package](../../../realtime/README.md).

## Integrations

`POST /realtime/tickets` is open to every integration token ([`route.WithAnyIntegration`](../../route/README.md#integration-scopes)), whatever its scopes: the socket only carries the events the integration already receives. With an integration's token, the ticket opens a socket for the integration, not a session, and counts as one API call against its rate limit.

`GET /realtime` with an integration's ticket:

- skips the Origin check: the ticket comes from the integration's token, which a browser never holds on its own, and integrations run as services that send no Origin;
- takes an optional `last_event_id` query parameter, the id of the last event the integration got (from a webhook or the socket), to catch up from; a value that is not an event id (UUIDv7) is a `400` before the ticket is used. A member's socket ignores it.

The socket receives the integration's events only; see [Integration sockets](../../../realtime/README.md#integration-sockets).

## GET /realtime/presence

Takes `user` query parameters (1 to 100). Users that are not members of the session workspace are left out of the answer.

## Errors

With realtime disabled (no cache store), `POST /realtime/tickets`, `GET /realtime` and `PUT /realtime/presence` answer `501` (`NoRealtime`); `GET /realtime/presence` reads everyone as offline.

## Dependencies

| Dependency                                          | Description                   |
|-----------------------------------------------------|-------------------------------|
| [`Realtime`](../../../realtime/README.md)           | Tickets, sockets, presence    |
| [`Workspaces`](../../../workspaces/README.md)       | Membership check for presence |
| [`OriginChecker`](../../middlewares/cors/README.md) | Allowed origins of the socket |
