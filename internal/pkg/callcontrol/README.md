# callcontrol

The control protocol between the API and the servers that carry the calls (nodes: SFUs and TURN servers): its messages, its transports, and the node's end. The API's end is in [callnodes](../callnodes/README.md).

This package uses no database, broker or setting, so that a node needs only the API's address and its own key.

> Only the SFU uses it yet: `cmd/turn` still reads the instance settings.

## Connection

| Item           | Value                                                                                    |
|----------------|------------------------------------------------------------------------------------------|
| Address        | `/sfu/control` under the API's public address, for SFUs and TURN servers                 |
| Subprotocol    | `busypeople-control.v1`                                                                  |
| Authentication | `Authorization: Bearer <node key>`; 401 when the key is unknown or revoked               |
| Frames         | JSON text, up to 1 MiB                                                                   |
| Heartbeat      | A ping every 10 s from both ends; closed after 30 s of silence                           |
| Reconnection   | After 0.5 s, doubling up to 30 s, random in part; back to 0.5 s after 30 s of connection |

| Close code | Meaning                                | What the node does              |
|------------|----------------------------------------|---------------------------------|
| 1001       | The API instance is stopping           | Reconnects within a second      |
| 1011       | The API failed                         | Reconnects with backoff         |
| 4400       | Invalid message                        | Reconnects with backoff         |
| 4401       | Key revoked                            | Logs an error, retries in 1 min |
| 4409       | Another process connected with the key | Logs an error, retries in 1 min |
| 4426       | Protocol version not supported         | Logs an error, retries in 1 min |

The SFU embedded in the API server uses `Pipe`, a connection within the process, with the same messages.

## Messages

`{"id": "<uuidv7>", "type": "device_left", "data": {...}}`, acknowledged with `{"type": "ack", "id": "<the same id>"}`.

| From | Type             | Data                                                                     |
|------|------------------|--------------------------------------------------------------------------|
| Node | `hello`          | Version, boot id, start time, clock, public IPs, rooms and their devices |
| SFU  | `room_opened`    | Workspace, call                                                          |
| SFU  | `room_closed`    | Workspace, call                                                          |
| SFU  | `device_left`    | Workspace, chat, call, user, device, whether it is a guest               |
| SFU  | `quota_reached`  | Workspace, chat, call                                                    |
| SFU  | `rooms`          | Rooms and their devices, the answer to `list_rooms`                      |
| Node | `load`           | Every 10 s: rooms and devices, or relays; bandwidth out; CPU             |
| API  | `welcome`        | Configuration, ended calls, removed devices, clock                       |
| API  | `config`         | The whole configuration, which replaces the previous one                 |
| API  | `call_ended`     | Call, reason                                                             |
| API  | `guest_removed`  | Call, guest, `issued_before`                                             |
| API  | `device_removed` | Call, guest, device, `issued_before`                                     |
| API  | `list_rooms`     | None                                                                     |

`issued_before` is a Unix time in milliseconds, on the API's clock: the SFU refuses the room tokens signed until then. In a configuration, the current key comes first.

## Delivery

- The node keeps `room_opened`, `room_closed`, `device_left` and `quota_reached` until they are acknowledged, and sends them again, in order, after a reconnection. It keeps 4,096 of them, then drops the oldest: the comparison of the rooms at the next connection makes up for it.
- `DeviceBack` drops the `device_left` of a device that came back, so that a long cut does not remove someone who is in the call.
- The API sends nothing again: at each connection, it compares the rooms with the calls.
- A message may come twice: a `Handler` must accept it.

## Usage

```go
dial, err := callcontrol.Dial("https://api.example.com", key)
client := callcontrol.NewClient(dial, handler, callcontrol.Identity{Version: version.Full()},
	callcontrol.DefaultTimings(), logger)
go client.Run(ctx) // until ctx ends
client.RoomOpened(callcontrol.RoomRef{Workspace: workspace, Call: call})
```

`Meter` measures the load a node reports: the bandwidth it sends, and its host's CPU (on Linux only; 0 elsewhere).

The node logs a warning when its clock is more than 5 seconds from the API's: room tokens expire by it.

## Metrics

| Metric                                  | Type    | Description                              |
|-----------------------------------------|---------|------------------------------------------|
| `bp_callcontrol_channel_connected`      | gauge   | 1 while the node is connected to the API |
| `bp_callcontrol_channel_events_waiting` | gauge   | Events the API has not acknowledged yet  |
| `bp_callcontrol_channel_resent_total`   | counter | Events sent again after a reconnection   |
| `bp_callcontrol_channel_dropped_total`  | counter | Events dropped as too many were waiting  |
