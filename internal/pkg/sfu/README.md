# sfu

The SFU (selective forwarding unit) of calls, run by [`cmd/sfu`](../../../cmd/sfu/README.md) (standalone, for production) or inside the API server (`SFU_EMBEDDED`, for development and a single small instance). That README documents its protocol for clients and [both setups](../../../cmd/sfu/README.md#running-the-sfu). One room per call: each device publishes its tracks and receives the others'. It stores nothing and trusts only [room tokens](../roomtoken/README.md). All it knows comes from the API, over the [control channel](../callcontrol/README.md): it reads no database, cache, broker or setting.

## Overview

| Part          | File             | Role                                                                                             |
|---------------|------------------|--------------------------------------------------------------------------------------------------|
| `Instance`    | `module.go`      | Signaling HTTP handler, rooms by call; answers 503 until the API gave the configuration.         |
| `Instance`    | `control.go`     | The node's end of the control channel: configuration, events of the calls, rooms and load.       |
| `session`     | `session.go`     | A signaling socket: join, keepalive, refresh, frame limit, queued writes, close codes.           |
| `room`        | `room.go`        | A call's room. Its state changes only on its loop (`do`, `call`): no lock on signaling state.    |
| `participant` | `participant.go` | A device: its publish and subscribe connections, negotiation, ICE restarts, mute, layers.        |
| `source`      | `forward.go`     | A published track (audio, video, screen) and its layers; outlives connections for reconnects.    |
| `downTrack`   | `forward.go`     | A source forwarded to one device: layer choice, switches on keyframes, rewritten seq/timestamps. |
| `consent`     | `bots.go`        | Who lets a bot of the call hear them.                                                            |

- A room takes no more people than its token's `MaxPeople` (devices of people already in always get in): 4413.
- A room ends at the newest token's `EndsAt` (from a `join` or a `refresh`), when the workspace runs out of its monthly call hours: its sockets close with 4410 and the reason `quota`, and the SFU sends `quota_reached` so the API ends the call. A room closed on `call_ended` gives the call's `end_reason` as the close reason.
- On `guest_removed`, the sockets of a guest who lost access to a call close with 4403, and the room tokens signed for them before are refused (`Claims.IssuedAt`). When only a device of theirs left the call (`device_removed`), it is closed with 4401, unless it joined again since with a newer token.
- A bot (a token with `Claims.Bot`) publishes nothing, does not count among the people nor keep the room open, and gets nothing of the videos, screens and answers. `takes` lets it have the audio of who accepted it only, on all their devices: nobody until the API tells their answer. A refusal (`refuse_audio`) applies at once, even with the control channel cut, is kept for as long as the call may last, and is undone only by a later answer. A bot that left is closed with 4403 and its tokens are refused.
- A device whose socket drops keeps its sources for the grace period (10 s); past it, the SFU sends `device_left` so the API takes it out of the call. A new `join` of the same device takes over; others keep their forwarded tracks, which switch to the new connection's packets on its next keyframe.
- One device shares its screen at a time: `takeScreen` mutes the screen of the device sharing until then, which gets `screen_taken`, when another's screen track arrives unmuted or is unmuted.
- Header extensions are dropped when forwarding, since their ids are negotiated per connection. The publisher's audio level is read first, for `speaking`.
- Keyframe requests (PLI, FIR) of subscribers go to the publisher for the layer they want, at most every 500 ms per layer.
- A packet lost on the way in is asked for (NACK) at most 4 times, every 100 ms, then left to the keyframe requests. pion asks again until the packet comes, by default: on a layer the browser paused, no newer packet comes, so the same packets were asked for without end, and the browser spent its uplink resending them instead of encoding. The SRTP replay window is 1024 packets, against pion's 64, so a retransmission that comes after many newer packets (a keyframe at 720p is dozens) is accepted instead of dropped as a replay, which left its packet asked for again.
- A forwarded video gets the simulcast layer of the quality its subscriber asked for (`layer`), else the nearest lower one, else the nearest higher one, among the layers that send. A browser pauses its higher layers when its bandwidth estimate drops, without ending their tracks: a layer with no packet for 1 s is skipped, so every 500 ms the room moves the tracks forwarding it to the nearest layer that sends, on that layer's next keyframe. A paused layer that sends again takes its tracks back after 2 s of sending, so that a layer paused and resumed in a row does not move them back and forth. When no layer sends, the tracks keep theirs. A source with one layer (audio, a video without simulcast) is never switched.
- A packet older than the newest one of its layer came late (a retransmission, or reordered). It does not tell that the layer sends: a browser may answer NACKs of a layer it paused. A track never switches layers on it: the retransmitted start of an old keyframe would start the track on an incomplete keyframe, with its sequence numbers and timestamps set back. It is forwarded to the tracks forwarding its layer, behind the newest packets, unless it is older than the packet the track switched to that layer on: its place went to the previous layer.
- While the control channel is cut, calls go on with the last configuration, and what happens in them is sent once it is back. Rooms that ended meanwhile are closed then.
- When a key of the room tokens is dropped, the sessions it let in close with 4401. Their devices keep their place for the grace period: they come back with a new token. The new keys are taken first, so that a new token always works.
- [`embedded`](embedded/module.go) runs the SFU in the API server (`SFU_EMBEDDED`), served by the [sfu REST resource](../rest/resources/sfu/README.md) at `embedded.Path`. It has no listener of its own, and its control channel stays within the process. Its capacity is half its UDP ports, as a device uses two. It is a package of its own so that `cmd/sfu` does not depend on what the API server uses.

## Metrics

Each SFU serves its own metrics, declared in [metrics.go](metrics.go) (`bp_sfu_<category>_...`): add them up across SFUs. Media bytes are counted per packet in atomic counters, and added to the metrics once per speaking tick, and when a track, a forwarded track or a device goes: nothing but an atomic add is done in the forwarding path.

| Metric               | Type    | Labels              | Description                                                                                                                                                                                |
|----------------------|---------|---------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `rooms_active`       | gauge   |                     | Call rooms open on this SFU                                                                                                                                                                |
| `rooms_participants` | gauge   |                     | Devices in the call rooms of this SFU                                                                                                                                                      |
| `rooms_joins_total`  | counter |                     | Sessions that joined a room: new devices, and devices reconnecting                                                                                                                         |
| `rooms_leaves_total` | counter | `reason`            | Devices that left a room: `left` (they said so), `timeout` (their session dropped and did not come back), `removed` (a guest who lost access, or a bot that left the call) or `call_ended` |
| `media_tracks`       | gauge   | `kind`              | Tracks published to this SFU: `audio`, `video` or `screen`                                                                                                                                 |
| `media_bytes_total`  | counter | `direction`, `kind` | Media payload bytes: `in` (from publishers) or `out` (forwarded to subscribers), by `kind` (`audio`, `video` or `screen`)                                                                  |

## Dependencies

| Dependency                                | Use                                                                             |
|-------------------------------------------|---------------------------------------------------------------------------------|
| [`callcontrol`](../callcontrol/README.md) | The connection to the API: configuration, events of the calls, load             |
| [`Metrics`](../metrics/exporter/README.md) | The metrics server, configured by the API (none when embedded: the API has its) |

## Configuration

| Env var               | Type             | Default | Validation            | Description                                                                                                                                                                                                                              |
|-----------------------|------------------|---------|-----------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `SFU_EMBEDDED`        | `bool`           | `false` |                       | Run the SFU inside the API server (read by `cmd/server`).                                                                                                                                                                                |
| `SFU_CONTROL_URL`     | `string`         |         | URL                   | The API's public address. Required, standalone only.                                                                                                                                                                                     |
| `SFU_CONTROL_KEY`     | `string`         |         |                       | The key the API gave for this SFU (`bpn_...`). Required, standalone only.                                                                                                                                                                |
| `SFU_LISTEN`          | `string`         | `:8090` |                       | Address of the signaling HTTP server.                                                                                                                                                                                                    |
| `SFU_UDP_PORT_MIN`    | `uint16`         | `50000` | `min=1024`            | Lowest UDP port of media.                                                                                                                                                                                                                |
| `SFU_UDP_PORT_MAX`    | `uint16`         | `50999` | `gtefield=UDPPortMin` | Highest UDP port of media.                                                                                                                                                                                                               |
| `SFU_LISTEN_IPS`      | `[]string`       |         | `dive,ip`             | Local addresses media uses (IPv4 or IPv6), comma-separated. Empty: all those of the host but loopback, each taking UDP ports.                                                                                                            |
| `SFU_PUBLIC_IPS`      | `[]string`       |         | `dive,ip`             | Public addresses of the host behind a 1:1 NAT, announced as ICE candidates. No STUN server is asked then.                                                                                                                                |
| `SFU_TRUSTED_PROXIES` | `[]netip.Prefix` |         | IPs or CIDRs          | Comma-separated IPs or CIDRs of the reverse proxies whose `X-Forwarded-For` gives the client address of sockets (standalone only: embedded, `REST_TRUSTED_PROXIES` applies). See [remoteaddr](../rest/middlewares/remoteaddr/README.md). |
| `SFU_METRICS_LISTEN`  | `string`         |         |                       | Address of the metrics server of this SFU, instead of the setting `metrics.sfu_listen` (standalone only).                                                                                                                                |

`Config.Timings` (join timeout, silence, grace, ICE restart, longest call, speaking interval) is not read from the environment: `DefaultTimings`, shorter in tests.
