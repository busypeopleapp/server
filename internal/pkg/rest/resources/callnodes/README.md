# resources/callnodes

REST endpoints for the servers that carry the calls (SFUs and TURN servers) and the keys of the calls.

## Overview

The rules are in the [callnodes](../../../callnodes/README.md) package. All endpoints require an authenticated instance administrator. None asks for a recent sign-in, so that scripts can add and remove nodes.

## Endpoints

| Method | Path                        | Auth                                                             | Status    | Description                          |
|--------|-----------------------------|------------------------------------------------------------------|-----------|--------------------------------------|
| GET    | `/calls/nodes`              | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200/206` | List nodes                           |
| GET    | `/calls/nodes/{id}`         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Get a node                           |
| POST   | `/calls/nodes`              | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `201`     | Register a node, and get its key     |
| PATCH  | `/calls/nodes/{id}`         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Change a node, drain it, put it back |
| POST   | `/calls/nodes/{id}/key`     | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Replace the key of a node            |
| DELETE | `/calls/nodes/{id}`         | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `204`     | Delete a node                        |
| GET    | `/calls/keys`               | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | State of the room and TURN keys      |
| POST   | `/calls/keys/{kind}/rotate` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md) | `200`     | Rotate the `room` or `turn` key      |

The nodes themselves connect to `/sfu/control`, a WebSocket outside the REST middlewares, with their key (see [callcontrol](../../../callcontrol/README.md)).

The POST routes take a JSON body, `{}` at least.

## GET /nodes — List nodes

| Field        | Source | Type     | Required | Description                                  |
|--------------|--------|----------|----------|----------------------------------------------|
| `name`       | query  | `string` | no       | Partial match on the name (case-insensitive) |
| `kind`       | query  | `string` | no       | `sfu` or `turn`                              |
| `order`      | query  | `string` | no       | `created` (default, oldest first) or `name`  |
| `order_desc` | query  | `bool`   | no       | Reverse the sort order                       |

Supports pagination via the `Range` header. A field that does not apply to a node, or is not known yet, is `null`, never 0: `calls` and `devices` of a TURN server, `relays` of an SFU, the load before the first one.

## POST /nodes — Register a node

| Field       | Source | Type       | Required  | Description                                                       |
|-------------|--------|------------|-----------|-------------------------------------------------------------------|
| `kind`      | body   | `string`   | yes       | `sfu` or `turn`                                                   |
| `name`      | body   | `string`   | yes       | 1 to 128 characters, unique                                       |
| `capacity`  | body   | `int`      | yes       | Devices of an SFU, relays of a TURN server: 1 to 100,000          |
| `url`       | body   | `string`   | SFU only  | Signaling address, `ws://` or `wss://`; refused for a TURN server |
| `turn_urls` | body   | `[]string` | TURN only | 1 to 8 `turn:` or `turns:` addresses; refused for an SFU          |
| `region`    | body   | `string`   | no        | Up to 64 characters, for information                              |
| `state`     | body   | `string`   | no        | `active` (default) or `draining`                                  |

Returns the `node`, its `key`, which cannot be read again, and `control_url`, the address of the API for the node (`REST_PUBLIC_URL`).

## PATCH /nodes/{id} — Change a node

The same fields but `kind`, all optional: an absent one is left. An empty `region` clears it.

## POST /nodes/{id}/key — Replace the key

| Field      | Source | Type   | Required | Description                                                               |
|------------|--------|--------|----------|---------------------------------------------------------------------------|
| `drop_old` | body   | `bool` | no       | Revoke the current key at once, instead of when the new one is first used |

Answers as `POST /nodes`.

## DELETE /nodes/{id} — Delete a node

| Field   | Source | Type   | Required | Description                                       |
|---------|--------|--------|----------|---------------------------------------------------|
| `force` | query  | `bool` | no       | Delete the node even in use, which ends its calls |

## POST /keys/{kind}/rotate — Rotate a key

| Field      | Source | Type     | Required | Description                                              |
|------------|--------|----------|----------|----------------------------------------------------------|
| `kind`     | path   | `string` | yes      | `room` or `turn`                                         |
| `drop_old` | body   | `bool`   | no       | For a key that leaked: remove every previous key at once |

Answers with the state of the key, as `GET /keys` has it. `rotatable` is false for `turn` while the `calls.turn_secret` setting is set, and the other fields are then `null`.

## Errors

| Type                | Status | When                                                                                  |
|---------------------|--------|---------------------------------------------------------------------------------------|
| `NotFound`          | `404`  | No such node                                                                          |
| `CallNodeInUse`     | `409`  | Deleting a node in use without `force`; `data` has `calls` and `devices`, or `relays` |
| `CallNodeNameUsed`  | `409`  | Another node has the name; also a field error on `name`                               |
| `CallNodeEmbedded`  | `409`  | Changing the embedded SFU                                                             |
| `CallTurnSecretSet` | `409`  | Rotating `turn` while `calls.turn_secret` is set                                      |
| `CallKeyRotating`   | `409`  | Rotating a key that nodes in service still wait for, without `drop_old`               |
| `InvalidRequest`    | `422`  | Invalid fields, each with its error                                                   |

## Dependencies

| Dependency                                  | Description                                  |
|---------------------------------------------|----------------------------------------------|
| [`CallNodes`](../../../callnodes/README.md) | Manages the nodes and the keys               |
| [`rest.Config`](../../README.md)            | The public URL of the API, for `control_url` |
