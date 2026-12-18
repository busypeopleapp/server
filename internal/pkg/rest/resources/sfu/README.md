# sfu (REST resource)

Serves the signaling socket of the [SFU](../../../sfu/README.md) when it runs inside the API server (`SFU_EMBEDDED=true`). Only loaded in that mode.

## Endpoints

| Method | Path   | Auth                            | Status | Description                   |
|--------|--------|---------------------------------|--------|-------------------------------|
| GET    | `/sfu` | room token, in the `join` frame | `101`  | Open the SFU signaling socket |

## GET /sfu

Registered with `rest.Server.AddRawRoute`, outside the typed pipeline: it is not in the OpenAPI specs. The room token travels in the socket's first frame, so the route has no authentication of its own. The protocol (subprotocol, frames, close codes) is in [cmd/sfu](../../../../../cmd/sfu/README.md).

## Dependencies

| Dependency                      | Description                       |
|---------------------------------|-----------------------------------|
| [`SFU`](../../../sfu/README.md) | The embedded SFU, serving sockets |
