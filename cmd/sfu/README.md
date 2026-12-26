# sfu

The SFU (selective forwarding unit) of calls, on `pion/webrtc`. It runs one room per call, takes each device's tracks and forwards them to the other devices in the room. It stores nothing and trusts only room tokens. The code is in [`internal/pkg/sfu`](../../internal/pkg/sfu/README.md).

| Part       | Role                                                                                                                                                            |
|------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------|
| API server | Call lifecycle, participants, ringing, room tokens, TURN credentials ([chats](../../internal/pkg/chats/README.md#calls)). Source of truth for who is in a call. |
| SFU        | Signaling socket and media forwarding, one room per call.                                                                                                       |
| Browser    | One signaling socket and two `RTCPeerConnection`s per call: **publish** (the browser offers its tracks) and **subscribe** (the SFU offers the others').         |

Media is encrypted between each browser and the SFU (DTLS-SRTP), not end to end. The SFU sees media in clear, private chats included.

## Connecting

Starting or joining a call on the API returns `{ call, sfu: { url, token, expires_at }, ice_servers }`. Open a WebSocket to `sfu.url` with the subprotocol `busypeople-sfu.v1`, and give `ice_servers` to both peer connections.

- Without that subprotocol, the upgrade answers HTTP 400. Another path than the one of `sfu.url` answers 404. An SFU that has not reached the API since it started answers 503: try again.
- An IP address opens at most 30 sockets a minute; more answer 429.
- The first frame must be `join`, within 5 s.
- A new person is refused once the room has as many people as the workspace allows (the token's `max`: the workspace setting within its plan): the socket closes with 4413. More devices of someone already in the room always get in.
- One session per device and room. A new `join` for a device already in the room replaces its session: the old socket closes with 4409.
- Send `ping` every 20 s. A socket silent for 60 s closes with 4408.
- A workspace whose quota has monthly call hours gets tokens with an end (`ends`, its call's share of the hours left): the room ends then, with 4410 and the reason `quota`. A `refresh` token brings the newest end.
- Tokens last 1 h (10 min for guests, people from outside the workspace) and calls up to 12 h. Send `refresh` with a new token (from the API's join) before `expires_at`, or the socket closes with 4401. Dropping a key of the tokens (`drop_old`, after a leak) also closes with 4401 the sockets it let in: ask for a new token and join again, the device keeps its place.

## Frames

Frames are JSON text frames with a `type`. A request that expects a reply carries an integer `id`, and the reply carries it back as `re`. Unknown types are ignored. A session sends at most 50 frames a second (extra ones are dropped), of up to 64 KiB each.

### Browser → SFU

| Frame              | Fields                                                  | Effect                                                                                                                                                             |
|--------------------|---------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `join`             | `token`                                                 | Enters the room named by the token. Reply: `joined`.                                                                                                               |
| `publish_offer`    | `sdp`                                                   | Offer of the publish connection. Send it again to add or remove a track, and for ICE restarts. Reply: `publish_answer`.                                            |
| `subscribe_answer` | `sdp`                                                   | Answer to the last `subscribe_offer`.                                                                                                                              |
| `candidate`        | `pc` (`publish` or `subscribe`), `candidate`            | Trickle ICE: an `RTCIceCandidateInit`, or `null` at the end of gathering.                                                                                          |
| `mute`             | `source` (`audio`, `video` or `screen`), `muted`        | The source is turned off or on. The track stays negotiated.                                                                                                        |
| `layer`            | `user`, `device`, `quality` (`low`, `medium` or `high`) | Simulcast layer to receive of that device's video. Defaults to `medium`.                                                                                           |
| `refresh`          | `token`                                                 | A new token for the same room and device. Replaces the session's expiry.                                                                                           |
| `refuse_audio`     | `bot`, `answer_number`                                  | Stops the audio of the caller to a bot at once, on all their devices. `answer_number` is the last answer the client knows (0 without one). Reply: `audio_refused`. |
| `leave`            |                                                         | Leaves the room now. The SFU closes the socket with 1000.                                                                                                          |
| `ping`             |                                                         | Reply: `pong`.                                                                                                                                                     |

### SFU → browser

| Frame                | Fields                                              | Meaning                                                                                                                                                                         |
|----------------------|-----------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `joined`             | `session`, `participants: [{user, device, tracks}]` | Reply to `join`: the other devices already in the room, with their tracks.                                                                                                      |
| `publish_answer`     | `sdp`                                               | Answer to `publish_offer`.                                                                                                                                                      |
| `subscribe_offer`    | `sdp`                                               | Offer of the subscribe connection, sent again whenever the forwarded tracks change. Only one is outstanding at a time: the next waits for its answer.                           |
| `candidate`          | `pc`, `candidate`                                   | The SFU's ICE candidates; `null` ends gathering.                                                                                                                                |
| `participant_joined` | `user`, `device`                                    | A device joined.                                                                                                                                                                |
| `tracks`             | `user`, `device`, `tracks: [{id, source, muted}]`   | A device's tracks changed. Sent before the `subscribe_offer` that carries the change.                                                                                           |
| `muted`              | `user`, `device`, `source`, `muted`                 | A device turned a source off or on.                                                                                                                                             |
| `screen_taken`       | `user`, `device`                                    | To the device sharing its screen when another starts sharing (`user`, `device`): stop sharing (`replaceTrack(null)`). Its screen is already muted.                              |
| `speaking`           | `user`, `device`, `level`                           | Audio level of a device, 0 (silence) to 127 (loudest). At most every 300 ms per device, only when it changes.                                                                   |
| `participant_left`   | `user`, `device`                                    | A device left, or its socket dropped and it did not come back within 10 s.                                                                                                      |
| `bots_changed`       | `call`, `bot`, `reason`                             | A bot of the call came or left (`reason`: `removed`, `left`, `expired`, `integration_off`), or whom it hears changed: read the consents again from the API. Never sent to bots. |
| `audio_refused`      | `bot`, `answer_number`                              | Reply to `refuse_audio`: the bot gets no audio of the caller any more.                                                                                                          |
| `pong`               |                                                     | Reply to `ping`.                                                                                                                                                                |
| `error`              | `code`, `message`, `re`                             | A request failed. The session stays open unless a close follows.                                                                                                                |

Error codes:

| Code                  | When                                                                                                     |
|-----------------------|----------------------------------------------------------------------------------------------------------|
| `bad_sdp`             | An offer or answer could not be applied, or no subscribe offer was waiting.                              |
| `kind_not_allowed`    | A publish offer sends video in an audio call.                                                            |
| `unknown_participant` | A `layer` frame names a device that is not in the room.                                                  |
| `unknown_bot`         | A `refuse_audio` frame names a bot that is not in the room. When it may still come, the refusal is kept. |
| `not_joined`          | A request came before `join`. The socket then closes with 4400.                                          |

### Close codes

| Code | When                                                                                                                                                                                                                                  |
|------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 1000 | After `leave`.                                                                                                                                                                                                                        |
| 1001 | The SFU is stopping.                                                                                                                                                                                                                  |
| 1011 | SFU failure.                                                                                                                                                                                                                          |
| 4400 | A frame is not JSON, or a request is out of order (an offer before `join`).                                                                                                                                                           |
| 4401 | The token is invalid, expired, or for another room or device; or the API was told that this device of a guest left. Ask the API for another token.                                                                                    |
| 4403 | A guest (someone from outside the workspace) lost access to the call, or a bot left it: do not reconnect.                                                                                                                             |
| 4408 | No `join` within 5 s, or a socket silent for 60 s.                                                                                                                                                                                    |
| 4409 | Replaced by a newer session of the same device.                                                                                                                                                                                       |
| 4410 | The call ended. The close reason is the call's `end_reason`: `empty`, `initiator`, `admin`, `quota` (the workspace used up its monthly call hours), `missed`, `declined` or `expired` (12 h); `ended` when the SFU does not know why. |
| 4413 | The call is full: the room has as many people as the token allows.                                                                                                                                                                    |

## Bots

An integration's bot joins with the token its [routes](../../internal/pkg/rest/resources/callbots/README.md) give, and the same protocol:

- It only listens: it publishes nothing (`publish_offer` is refused), and gets audio tracks only.
- It gets the audio of the people who accepted it, and of nobody else. The SFU enforces it: a person's audio is not forwarded until the API tells they accepted.
- `tracks`, `muted` and `speaking` tell it nothing of videos and screens, nor how loud those it does not hear are.
- It does not count in the size of the call. It appears neither among the participants of `joined` nor in `participant_joined` and `participant_left`: clients read the bots of a call from the API.
- Its socket closes with 4403 once it left the call or was removed. After a lost connection, join again on the API for a token.

A client that gets `refuse_audio: true` with its access uses `refuse_audio` to refuse a bot, then records the answer on the API. An SFU without it takes no bot.

## Media

- Each direction has one offerer: the browser on the publish connection, the SFU on the subscribe connection. Neither side ever has to resolve glare. Use `bundlePolicy: "max-bundle"`.
- The publish offer's sections are read in order: the first audio section is the microphone (`audio`), the first video section the camera (`video`), the second video section the screen (`screen`). Keep a section and use `replaceTrack(null)`, or `mute`, rather than removing it; a section turned `inactive` or `recvonly` removes the track for everyone.
- **audio**: Opus, required, with DTX and in-band FEC. The SFU negotiates the RFC 6464 audio level extension (`urn:ietf:params:rtp-hdrext:ssrc-audio-level`), which it reads for `speaking`.
- **video**: VP8, with H.264 as a fallback, simulcast with three encodings, `rid` `q` (low), `h` (medium) and `f` (high). Each subscriber gets the layer it asked for with `layer` (else the nearest one the sender sends). The SFU switches layers on keyframes. Video in an audio call is refused (`kind_not_allowed`).
- **screen**: one encoding, forwarded as is. One device shares its screen at a time: when a device starts sharing (its screen track arrives unmuted, or it unmutes it), the device sharing until then is sent `screen_taken` and its screen is muted for everyone (`muted`). Stop capturing on `screen_taken`; sharing again (`mute` with `muted: false`) takes the screen back.
- Every forwarded track has the msid `"{user}/{device} {source}"`: the stream id is `user/device`, the track id `audio`, `video` or `screen`. Map tracks to people from the SDP alone.
- The first `subscribe_offer` comes once another device publishes a track.
- When the subscribe connection's ICE stays `disconnected` for 5 s (or fails), the SFU restarts ICE with a new `subscribe_offer`. Restart ICE on the publish connection yourself (`publish_offer` with `iceRestart`).

## Reconnecting

When a socket drops, the device's forwarded tracks stay for 10 s (the others see a frozen frame), then the others get `participant_left`. A `join` with the same device within that time takes its place back, with no `participant_left` or `participant_joined`. After a reconnect, open both peer connections anew: the SFU closes the previous ones, and tracks the device no longer publishes after 10 s are removed.

A device that does not come back in time is also taken out of the call on the API, as if it had called leave (the SFU tells the API): the others get `call.updated`, or `call.ended` when it was the last one. A device that sends `leave` should also call the API's leave, as before.

## Running the SFU

Pick one of two setups. Browsers never see the difference: the API hands them the address in `sfu.url`.

| Setup                              | For                                           | How                                                                  |
|------------------------------------|-----------------------------------------------|----------------------------------------------------------------------|
| **Embedded** (`SFU_EMBEDDED=true`) | Development, and a single small instance      | The API server runs the SFU itself, at `/sfu`                        |
| **Standalone** (`cmd/sfu`)         | Production, several API instances, many calls | SFU servers of their own, registered on the API and connected to it  |

While an embedded SFU is up, it takes every new call: the standalone ones get none. Turn `SFU_EMBEDDED` off to use them.

The SFU needs no database, Redis, RabbitMQ or `SETTINGS_KEY`. It opens one connection to the API, the [control channel](../../internal/pkg/callcontrol/README.md), which gives it its configuration and the events of its calls. Calls going on continue while that connection is cut.

### Embedded: development and a single small instance

1. Set `SFU_EMBEDDED=true` on the API server (`.env.dist` does). It registers itself, as the node `embedded`.
2. Calls use `ws(s)://<REST_PUBLIC_URL host>/sfu`, through whatever already serves the API (no proxy route to add).
3. Open the UDP port range (`SFU_UDP_PORT_MIN` to `SFU_UDP_PORT_MAX`) on the API host. Behind a 1:1 NAT (a container, a cloud VM with a private address), set `SFU_PUBLIC_IPS`.

Only for **one API instance**. Every device of a call must reach the same room, and a load balancer would spread them over instances. Each API deploy or restart also drops the calls in progress, and media forwarding shares the API's CPU and bandwidth. `SFU_LISTEN` does not apply.

### Standalone: production and scaling

1. Leave `SFU_EMBEDDED` unset on the API servers.
2. Register the SFU as an instance administrator: `POST /calls/nodes` with its kind (`sfu`), a name, its address (for example `wss://sfu.example.com/`) and its capacity in devices (see [callnodes](../../internal/pkg/rest/resources/callnodes/README.md)). The answer has its key, shown once. A new instance can register it with `INIT_CALLS_NODES` instead (see [initialization](../../internal/pkg/initialization/README.md)).
3. Run `cmd/sfu` with `SFU_CONTROL_URL`, the public address of the API, `SFU_CONTROL_KEY`, that key, and the `SFU_*` variables below. Each release ships it as the image `$CI_REGISTRY_IMAGE/sfu:<tag>` (signaling on `8090`; publish the UDP range too, or use host networking), and as `sfu-<os>-<arch>` binaries next to the server's (see [the images](../../deployments/compose/README.md#the-images)).
4. Put it behind a TLS reverse proxy forwarding WebSocket upgrades to `SFU_LISTEN` (for example `wss://sfu.example.com/` to `:8090`), and set `SFU_TRUSTED_PROXIES` to that proxy's address, so the per-address connection limit sees the clients, not the proxy. The SFU only accepts sockets on the path of its registered address.
5. Open the UDP port range on the SFU host to the internet, and set `SFU_PUBLIC_IPS` when it sits behind a 1:1 NAT.
6. For people behind strict firewalls, run the TURN server ([`cmd/turn`](../turn/README.md)) and register it: browsers then relay through it to the SFU.

The API servers then scale independently of calls: deploy them freely, add instances, calls keep running on the SFU. One key is for one process: two SFUs sharing it keep disconnecting each other, and the API reports it (`key_conflict_at`).

### Scaling

- **A call stays on one SFU** until it ends. A new call goes to the least loaded SFU, the one with the lowest share of its capacity in use, among those active and up. When they are all full, it still does, and the API logs a warning. When none is up, it goes to the one seen last, and when all are draining, lost or never connected, the call is refused with 503 (`NoMediaServer`).
- **An SFU silent for 5 minutes is lost**: the API ends its calls, and people can start new ones on the others. Time during which the API itself is down does not count.
- **Bandwidth is the limit, then CPU.** The SFU forwards without transcoding. Each person receives every other person's stream, so a call of `n` people costs the SFU about `n × (n − 1)` forwarded streams: roughly 40 kbit/s per audio stream and, for video, the layer each viewer asked for (low for thumbnails, about a few hundred kbit/s at medium, more at high).
- **UDP ports.** Each device has two connections (publish and subscribe), and each takes a port per local address media uses, plus one per STUN address of `calls.ice_urls`, unless `SFU_PUBLIC_IPS` is set: the SFU then knows its public address and asks no STUN server. With one address and `SFU_PUBLIC_IPS`, that is two ports per device: the default 1000 ports serve about 500 devices. By default, media uses every address of the host but loopback, IPv6 included: on a host with several (Docker's bridges, with host networking), set `SFU_LISTEN_IPS` to those clients reach.
- **Restarts end the calls in progress** (devices reconnect, then leave after 10 s if the SFU is still away): drain it first.
- **Room size** is capped per workspace by the call size (workspace setting within its plan's `call_participants`).
- **Call hours** are capped per workspace and calendar month by its quota's `call_hours`: rooms end at their token's `ends`, and the API ends the calls past the limit.

#### The capacity of an SFU

Its `capacity` is in devices. Set it to the lowest of what these allow:

| Limit         | Devices                                                                                                |
|---------------|--------------------------------------------------------------------------------------------------------|
| Bandwidth out | About 4 Mbit/s each. Count what the host really sends, not what is advertised, and keep a quarter free |
| UDP ports     | 2 ports each with one address and `SFU_PUBLIC_IPS`: half the size of the range (see "UDP ports" above)  |

When a TURN server shares the host, it shares its bandwidth too: lower the capacity to match.

#### When to add or remove one

Starting points, to adjust with real traffic (`GET /calls/nodes` gives the devices, the capacity, the bandwidth and the CPU of each):

| Signal                                                       | Action                             |
|--------------------------------------------------------------|------------------------------------|
| Devices over 70 % of the capacity of all SFUs, at daily peak | Add an SFU                         |
| No SFU with room left for the largest call allowed           | Add an SFU                         |
| Bandwidth out of an SFU over 80 % of its link                | Lower its `capacity`, or add one   |
| The others would carry the peak under 50 %, for two weeks    | Remove an SFU                      |

The second one matters since a call is placed when it starts, before anyone knows how large it gets. A call is never larger than its SFU: larger calls need larger SFUs. More calls, or surviving the loss of an SFU, need more of them.

#### Adding an SFU

Follow the steps [above](#standalone-production-and-scaling) on its host, with a name, an address and a key of its own. As the least loaded one, it gets the next calls; those going on stay where they are. To check its connection first, register it as `draining`, and set it to `active` once its `health` is `up`.

**Allow its address in the web app first.** Browsers connect to it straight from the web app, whose Content-Security-Policy must list it (`connect-src`): otherwise its calls fail, though the SFU is `up`. The address may be on any domain, as the SFU accepts every origin (the room token is what lets a device in), with a certificate valid for its name. Giving all the SFUs names under a domain of their own lets one wildcard allow them all, such as `wss://*.calls.example.com` for `wss://sfu-1.calls.example.com/`. An embedded SFU is on the API's address, already allowed.

#### Removing an SFU

1. Check that the others can carry its calls, then set its state to `draining`: it gets no new call. People can still join those going on.
2. Wait until `in_use` is false, 12 hours at most (the longest call).
3. Stop it, then delete it. Take it out of `INIT_CALLS_NODES` too, or the next `init` registers it again.

Setting it back to `active` cancels the removal. In a hurry, delete it with `force=true`: its calls end at once. Never just stop an SFU that has calls: their media stops, and they only end 5 minutes later.

#### Upgrading without ending calls

With two SFUs or more, one at a time: drain it, wait until `in_use` is false, upgrade it, set it back to `active`. It stays drained through the restart. With a single one, a restart ends the calls.

#### On Kubernetes, or with scripts

- One key is for one process, so raising the `replicas` of a Deployment does not work: use a Deployment per registered SFU.
- Whatever removes a pod must drain its SFU first: stopping it within seconds ends its calls.
- The routes ask for no recent sign-in, so a script can add, drain and delete SFUs. The API starts and stops no machine itself.

### Upgrading from a shared database

Until v1.11, `cmd/sfu` read the database, the cache and the broker of the API, and the settings `calls.sfu_url` and `calls.sfu_secret` named it. Both settings are gone. **With the embedded SFU, there is nothing to do.** With a standalone one, calls going on end with the upgrade:

1. Take `chats.calls.sfu_url` and `chats.calls.sfu_secret` out of `INIT_SETTINGS`, if they are there: `init` stops on a setting it does not know.
2. Turn `SFU_EMBEDDED` off on the API servers if it is on. `calls.sfu_url` used to win over the embedded SFU; now the embedded SFU wins.
3. Upgrade the API servers, with their migrations.
4. Register the SFU, with the address that was in `calls.sfu_url` (step 2 above).
5. Start the new `cmd/sfu` with `SFU_CONTROL_URL` and `SFU_CONTROL_KEY`. Remove its database, Redis, RabbitMQ and `SETTINGS_KEY` variables: it no longer reads them.

Until step 4, calls start without media server. Between steps 4 and 5, they are refused with 503.

## Configuration

A standalone SFU gets the rest of its configuration from the API, and follows its changes: the keys that check the room tokens, its own address, the STUN servers of `calls.ice_urls` (to find its public address, without `SFU_PUBLIC_IPS`), and the [metrics settings](../../internal/pkg/metrics/exporter/README.md#settings).

| Env var               | Type             | Default | Validation            | Description                                                                                                                                                                                     |
|-----------------------|------------------|---------|-----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `SFU_EMBEDDED`        | `bool`           | `false` |                       | Run the SFU inside the API server, at `/sfu` (read by `cmd/server`; development and single small instances).                                                                                    |
| `SFU_CONTROL_URL`     | `string`         |         | URL                   | The API's public address. Required, standalone only.                                                                                                                                            |
| `SFU_CONTROL_KEY`     | `string`         |         |                       | The key the API gave for this SFU (`bpn_...`). Required, standalone only.                                                                                                                       |
| `SFU_LISTEN`          | `string`         | `:8090` |                       | Address of the signaling HTTP server (standalone only).                                                                                                                                         |
| `SFU_UDP_PORT_MIN`    | `uint16`         | `50000` | `min=1024`            | Lowest UDP port of media.                                                                                                                                                                       |
| `SFU_UDP_PORT_MAX`    | `uint16`         | `50999` | `>= SFU_UDP_PORT_MIN` | Highest UDP port of media.                                                                                                                                                                      |
| `SFU_LISTEN_IPS`      | `[]string`       |         | IP addresses          | Local addresses media uses (IPv4 or IPv6), comma-separated. Empty: all those of the host but loopback, each taking UDP ports.                                                                   |
| `SFU_PUBLIC_IPS`      | `[]string`       |         | IP addresses          | Public addresses of the host behind a 1:1 NAT (a container), announced as ICE candidates. No STUN server is asked then.                                                                         |
| `SFU_TRUSTED_PROXIES` | `[]netip.Prefix` |         | IPs or CIDRs          | Comma-separated IPs or CIDRs of the reverse proxies whose `X-Forwarded-For` gives the client address (standalone only: embedded, `REST_TRUSTED_PROXIES` applies). Empty, the header is ignored. |
| `SFU_METRICS_LISTEN`  | `string`         |         |                       | Address of the metrics server of this SFU, instead of the setting `metrics.sfu_listen` (standalone only).                                                                                       |

Room, user, device and kind come from the [room token](../../internal/pkg/roomtoken/README.md#room-tokens) alone. The SFU checks tokens with public keys: it cannot make one.

The SFU logs sessions (call, user, device, duration, close code), never media, with `server: sfu`, embedded or not ([log](../../internal/pkg/log/README.md#server)).
