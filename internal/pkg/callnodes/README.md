# callnodes

The registry of the servers that carry the calls (nodes: SFUs and TURN servers), and the ring of the keys that sign the room tokens and the TURN credentials.

## Overview

Instance admins register the nodes, with the [routes](../rest/resources/callnodes/README.md) or with `INIT_CALLS_NODES` (see [initialization](../initialization/README.md)). Each gets a key of its own, to connect to the API.

> Nodes cannot connect yet: every one shows as `registered`, and the calls still use `calls.sfu_url` or the embedded SFU (see [chats](../chats/README.md)). The columns a connection fills (`last_seen_at`, `status`, `acked_key`...) stay empty until then.

## Nodes

- `Create` registers a node and returns its key, once: `bpn_` and 32 random bytes in base64url. The database holds only its SHA-256.
- `Update` changes the name, the addresses, the region, the capacity and the state. The kind never changes. A change that changes nothing is not logged.
- `ReplaceKey` gives a new key. The node's current one works until the new one is first used (`KeyPending`), or is revoked at once with `dropOld`.
- `Delete` revokes a node. One in use is refused (`InUseError`), unless `force` is true. The TURN key rotates after a TURN server, which knew it.
- `Seed` creates the nodes of `INIT_CALLS_NODES` that are missing: none has their name **or** their key. It marks the listed ones (`FromInit`), and unmarks the others.
- `List` and `Get` read the primary database: a late replica could show a node without the calls just placed on it.

The embedded SFU (`Embedded`) is a node without key, which nobody can change (`ErrEmbedded`).

Each change is in the [admin log](../adminlogs/README.md): subject `call_node`, with the fields set at the creation, or the new and previous (`previous_<field>`) values of those changed. Never a key.

### State and health

The state is the admin's choice: `active`, or `draining` for no new call. The health is what the API observes. It is computed on each read, not stored:

| Health       | When                                                                   |
|--------------|------------------------------------------------------------------------|
| `registered` | The node never connected                                               |
| `up`         | It gave a sign of life in the last 30 seconds                          |
| `down`       | It is silent                                                           |
| `lost`       | It has been down for 5 minutes, since `down_since`: its calls are over |

An SFU `AcceptsCalls` when it is up and active; while the embedded SFU is up, only that one does.

A node is `InUse`:

- for an SFU, while it has ongoing calls in the database, whatever its health
- for a TURN server, while it is up and has open relays, or was set to draining less than a minute ago: devices that just received its addresses are still opening their relay

`Update` and `Delete` lock the node's row, as placing a call on it must: once a node is draining, no call can be placed on it.

## Keys

| Kind   | Key                      | Used for                                                                             |
|--------|--------------------------|--------------------------------------------------------------------------------------|
| `room` | Ed25519                  | Room tokens (see [roomtoken](../roomtoken/README.md)): SFUs get only the public part |
| `turn` | 32 random bytes, as text | TURN credentials: every TURN server knows it                                         |

Secrets are encrypted with [sealed](../sealed/README.md), under `SETTINGS_KEY`. When an instance admin sets the `calls.turn_secret` setting, it is used instead of the `turn` key, which no longer rotates (`ErrTURNSecretSet`).

The newest key of a kind is the current one. A rotation adds a key, then:

1. It waits for every node in service (`up` or `down`) to hold the new key. Those that never connected, and the lost ones, do not count: they get the keys when they connect. Meanwhile, another rotation is refused (`ErrKeyRotating`).
2. The previous key then works for an hour, as long as the tokens it signed.
3. It is deleted. A `turn` key stays 12 hours in all, the longest call, to refresh the relays opened with it.

`RotateKey` with `dropOld`, for a key that leaked, deletes every previous key at once, even during a rotation. It is in the admin log (subject `call_key`).

`JobsModule` runs `MaintainKeysOnce` every 30 seconds, on one API server at a time: it creates the missing keys, rotates those older than 90 days, and carries out the steps above.

## Dependencies

| Dependency                              | Description                                         |
|-----------------------------------------|-----------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)   | Records the changes                                 |
| [`Settings`](../settings/README.md)     | Tells whether an instance admin set the TURN secret |
| [`db.Handler`](../db/README.md)         | The nodes and keys (`calls_nodes`, `calls_keys`)    |
| [`SensitiveKey`](../settings/README.md) | Encrypts the secrets of the keys                    |
