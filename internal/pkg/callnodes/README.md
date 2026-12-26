# callnodes

The registry of the servers that carry the calls (nodes: SFUs and TURN servers), and the ring of the keys that sign the room tokens and the TURN credentials.

## Overview

Instance admins register the nodes, with the [routes](../rest/resources/callnodes/README.md) or with `INIT_CALLS_NODES` (see [initialization](../initialization/README.md)). Each gets a key of its own, to connect to the API.

## Nodes

- `Create` registers a node and returns its key, once: `bpn_` and 32 random bytes in base64url. The database holds only its SHA-256.
- `Update` changes the name, the addresses, the region, the capacity and the state. The kind never changes. A change that changes nothing is not logged.
- `ReplaceKey` gives a new key. The node's current one works until the new one is first used (`KeyPending`), or is revoked at once with `dropOld`.
- `Delete` revokes a node. One in use is refused (`InUseError`), unless `force` is true: the calls going on on an SFU then end (`CallNodeLost`, handled by [chats](../chats/README.md)). The TURN key rotates after a TURN server, which knew it.
- `Seed` creates the nodes of `INIT_CALLS_NODES` that are missing: none has their name **or** their key. It marks the listed ones (`FromInit`), and unmarks the others.
- `List` and `Get` read the primary database: a late replica could show a node without the calls just placed on it.

The embedded SFU (`Embedded`) is a node without key, which nobody can change (`ErrEmbedded`). `Control.Embedded` registers it as it connects, within the process.

Each change is in the [admin log](../adminlogs/README.md): subject `call_node`, with the fields set at the creation, or the new and previous (`previous_<field>`) values of those changed. Never a key.

### State and health

The state is the admin's choice: `active`, or `draining` for no new call. The health is what the API observes. It is computed on each read, from the last sign of life and `down_since`:

| Health       | When                                                                   |
|--------------|------------------------------------------------------------------------|
| `registered` | The node never connected                                               |
| `up`         | It gave a sign of life in the last 30 seconds                          |
| `down`       | It is silent                                                           |
| `lost`       | It has been down for 5 minutes, since `down_since`: its calls are over |

`JobsModule` runs `CheckNodesOnce` every 30 seconds, on one API server at a time. It notes since when each silent node is down (`down_since`), then, for a lost SFU:

- its ongoing calls end (`CallNodeLost`, handled by [chats](../chats/README.md)); at each check, should some be left
- the embedded one is deleted: it is no longer enabled

When the previous check is more than 90 seconds old (`AwayAfter`), the API itself was away, and the nodes could not reach it: the 5 minutes of those that are down start again. A node that never connected is not checked. A lost node that connects again is up.

An SFU `AcceptsCalls` when it is up and active; while the embedded SFU is up, only that one does.

A node is `InUse`:

- for an SFU, while it has ongoing calls in the database, whatever its health
- for a TURN server, while it is up and has open relays, or was set to draining less than a minute ago: devices that just received its addresses are still opening their relay

### Placing a call

`Place` chooses the SFU of a call, in the transaction that saves it. In order:

1. the embedded SFU, while it is up
2. the least loaded SFU that is active and up: the lowest ratio of devices to capacity, then the first registered
3. the active one seen last, when none is up

Devices are counted in the calls of the database, not taken from what the SFU tells, which is up to 10 seconds old. When every SFU is full, the least loaded one still gets the call, with a warning in the logs. The region is not used.

An SFU that is draining, lost or never connected gets no call: `ErrNoMediaServer` when only such ones are left. With no SFU registered at all, calls have no media server.

`Place` locks the node's row until the end of the transaction, and so do `Update` and `Delete`: once a node is draining, no call can be placed on it. A node drained or deleted while a call is being placed is skipped for the next one.

`Access` then gives a device the address of the SFU and a room token, signed with the newest key that this SFU acknowledged.

### Choosing the TURN servers

`TURNServers` gives a device the addresses (`turn_urls`) of `TURNServersPerDevice` (2) TURN servers at most, and credentials for them: the least loaded of those active and up, by their open relays over their capacity. Among equals, chance decides. Browsers may open a relay on every server they get, so giving more would not share the load.

When there is none, it gives the addresses the caller has for servers that are not nodes (the `turn:` ones of `calls.ice_urls`, such as a coturn).

All TURN servers take the same credentials, signed with the newest key that those in service (`up` or `down`) all acknowledged. It gives nothing when no TURN server is registered, unless an instance admin set `calls.turn_secret`.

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

`JobsModule` also runs `MaintainKeysOnce` every 30 seconds, on one API server at a time: it creates the missing keys, rotates those older than 90 days, and carries out the steps above.

Every change of a node or a key is announced to all the API instances (`CallNodesChanged`, on the broker's settings channel): each sends its new configuration to the nodes connected to it, and disconnects those whose key was revoked.

## Control channel

`Control` (`ControlModule`, on the API server only) is the API's end of the [control protocol](../callcontrol/README.md), served at `/sfu/control`. A node connects with its key as bearer token. An IP address may try 30 times a minute.

When a node says hello, `Control`:

1. Checks its key again, and writes the connection on its row (`session`): it replaces any other. A new key becomes the node's at its first use. A process that comes back after another replaced it shares its key: `key_conflict_at`.
2. Subscribes to the events of the workspaces of its rooms, which wait until step 4.
3. Compares its rooms with the calls (below).
4. Answers `welcome`: the configuration, and what changed while it was away.

Then the calls' events go to the node that has their room, and the node's events to the [chats](../chats/README.md) package, through the outbox. They are acknowledged once saved there: when that fails, the connection closes with 1011 and the node sends them again.

A connection closes with 4401 when its key was revoked, and with 4409 when another replaced it, seen at the next load at the latest (10 seconds). The configuration is also checked every minute, in case an announcement was lost.

### Comparing the rooms

| The SFU has       | The database has                   | Result                                                          |
|-------------------|------------------------------------|-----------------------------------------------------------------|
| A room            | An ended call, or none             | `call_ended`                                                    |
| A guest's device  | That device not in the call        | `device_removed`                                                |
| A member's device | That device not in the call        | Nothing                                                         |
| No such device    | A device in a call of the node     | It leaves the call when the SFU lacks it twice, 30 s apart      |
| No such bot       | A bot said connected               | It is said disconnected when the SFU lacks it twice, 30 s apart |
| A room            | Bots invited to its call, or in it | `bots` of `welcome`: those that left, everyone's last answer    |

A device that joined less than a minute ago does not leave: it may not have reached the SFU yet. It is looked for again every 30 seconds until it is there, or gone. So is a bot. A room that opens later gets the bots of its call the same way, with `bot_changed`.

### Bots

An SFU tells its `features` when it connects, kept with its status. `TakesBots` says whether it takes [bots](../callcontrol/README.md#bots), and `RoomAccess.Bots` gives it with each access. An older SFU does not: upgrade the SFUs before inviting bots to calls.

### What a node may do

- An SFU acts only on the calls placed on it (`chats_calls.node`): anything else is acknowledged and ignored. The chat of a call is read in the database, not taken from the node.
- A TURN server may only send `hello`, `load` and `ack`.
- An unknown message, or one out of order, closes the connection with 4400.

### Metrics

| Metric                                   | Type      | Labels              | Description                                                                   |
|------------------------------------------|-----------|---------------------|-------------------------------------------------------------------------------|
| `bp_callnodes_control_nodes`             | gauge     | `kind`              | Nodes connected to this API instance                                          |
| `bp_callnodes_control_messages_total`    | counter   | `direction`, `type` | Messages, `in` from the nodes and `out` to them                               |
| `bp_callnodes_control_ack_seconds`       | histogram | `type`              | Time until a node acknowledged a message                                      |
| `bp_callnodes_control_resyncs_total`     | counter   |                     | Connections of SFUs whose rooms were compared with the calls                  |
| `bp_callnodes_control_differences_total` | counter   | `kind`              | Differences fixed: `call_ended`, `guest_removed`, `device_left` or `bot_lost` |
| `bp_callnodes_nodes_lost_total`          | counter   | `kind`              | Nodes lost: down for 5 minutes                                                |
| `bp_callnodes_nodes_calls_ended_total`   | counter   |                     | Calls ended as their SFU was lost                                             |

## Dependencies

| Dependency                              | Description                                                         |
|-----------------------------------------|---------------------------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)   | Records the changes                                                 |
| [`Broker`](../broker/README.md)         | Announces the changes, and carries the events of the calls          |
| [`Settings`](../settings/README.md)     | The TURN secret an instance admin set, and the nodes' configuration |
| [`db.Handler`](../db/README.md)         | The nodes and keys (`calls_nodes`, `calls_keys`)                    |
| [`SensitiveKey`](../settings/README.md) | Encrypts the secrets of the keys                                    |
