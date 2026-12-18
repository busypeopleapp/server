# turn

The STUN/TURN server of calls, on `pion/turn`, run by [`cmd/turn`](../../../cmd/turn/README.md), which documents how to run it. It answers STUN binding requests, so devices find their public address, and relays the media of devices that cannot reach the SFU directly (strict NATs and firewalls). It stores nothing and accepts only the short-lived TURN REST credentials the API hands out ([`chats.TURNCredentials`](../chats/README.md#calls)).

## Overview

| Part            | File        | Role                                                                                                   |
|-----------------|-------------|--------------------------------------------------------------------------------------------------------|
| `Instance`      | `module.go` | Listeners (UDP and TCP on one port, TLS), credentials, the quota per user, the peer filter, the events |
| `PublicPeer`    | `peers.go`  | Whether a relay may reach an address by default                                                        |
| `certLoader`    | `certs.go`  | The TLS certificate, read again when its files change                                                  |
| `loggerFactory` | `logger.go` | pion's logs to zap                                                                                     |

- **Credentials.** The username is `<expiry unix time>:<user id>`, the password the base64 HMAC-SHA1 of the username with the instance setting `calls.turn_secret` (category `chats`), read at each request (the settings cache it). An expired username, a malformed one or another secret is refused; with an empty secret, everyone is. The user id names the relays' holder.
- **Quota.** A user holds at most `TURN_USER_ALLOCATIONS` relays at once (486 Allocation Quota Reached past it). A call needs one per device, two at most.
- **Peers.** A relay only reaches public addresses (`PublicPeer`): loopback, private (RFC 1918, `fc00::/7`), link-local, shared (`100.64.0.0/10`), multicast, unspecified, documentation, benchmarking, reserved, NAT64 and 6to4 ones are refused, IPv4-mapped IPv6 addresses by their IPv4 address. Otherwise anyone holding credentials could reach the network the TURN server sits in. `TURN_ALLOWED_PEERS` lets private ranges through, for an SFU on a private network next to it.
- **Listeners.** STUN and TURN on UDP and TCP on the same port (`TURN_LISTEN`), and TURN over TLS (`turns:`) on `TURN_TLS_LISTEN` when a certificate is set. The relays themselves are UDP, on ports from `TURN_RELAY_PORT_MIN` to `TURN_RELAY_PORT_MAX`, announced at `TURN_PUBLIC_IP`.
- **TLS certificate.** Read at start (a missing or unreadable one fails the start), then again at a handshake when one of its files changed: renewals need no restart. A renewal that cannot be read keeps the previous certificate.
- **Logs.** pion logs each request a client got wrong as an error: they are warnings here, and its info is debug. Refused credentials are logged at debug level, a reached quota at info.

## Metrics

Each TURN server serves its own metrics (instance setting `metrics.turn_listen`, see the [exporter](../metrics/exporter/README.md)), declared in [metrics.go](metrics.go) (`bp_turn_<category>_...`): add them up across servers.

| Metric                              | Type    | Labels     | Description                                                                                              |
|-------------------------------------|---------|------------|----------------------------------------------------------------------------------------------------------|
| `bp_turn_allocations_active`        | gauge   | `protocol` | Relays open, by transport of the client: `udp`, `tcp` or `tls`                                           |
| `bp_turn_allocations_created_total` | counter | `protocol` | Relays opened, by transport of the client                                                                |
| `bp_turn_allocations_refused_total` | counter | `reason`   | Requests refused: `auth` (bad or expired credentials), `quota` (too many relays) or `peer` (not allowed) |

## Dependencies

| Interface  | Provider                            | Use                       |
|------------|-------------------------------------|---------------------------|
| `Settings` | [`settings`](../settings/README.md) | Reads `calls.turn_secret` |

## Configuration

| Env var                 | Type       | Default      | Validation                | Description                                                                                    |
|-------------------------|------------|--------------|---------------------------|------------------------------------------------------------------------------------------------|
| `TURN_LISTEN`           | `string`   | `:3478`      |                           | Address of STUN and TURN, on UDP and TCP both                                                  |
| `TURN_TLS_LISTEN`       | `string`   | `:5349`      |                           | Address of TURN over TLS (`turns:`), with a certificate                                        |
| `TURN_TLS_CERT_FILE`    | `string`   |              | with `TURN_TLS_KEY_FILE`  | PEM certificate, with its chain, of TURN over TLS; none without it. Read again when it changes |
| `TURN_TLS_KEY_FILE`     | `string`   |              | with `TURN_TLS_CERT_FILE` | PEM key of that certificate                                                                    |
| `TURN_PUBLIC_IP`        | `string`   |              | required, IP address      | Address relays are announced at: the host's public address                                     |
| `TURN_RELAY_ADDRESS`    | `string`   | `0.0.0.0`    | IP address                | Local address relays listen on                                                                 |
| `TURN_RELAY_PORT_MIN`   | `uint16`   | `51000`      | `min=1024`                | Lowest UDP port of relays                                                                      |
| `TURN_RELAY_PORT_MAX`   | `uint16`   | `51999`      | `>= TURN_RELAY_PORT_MIN`  | Highest UDP port of relays                                                                     |
| `TURN_REALM`            | `string`   | `busypeople` | required                  | TURN realm                                                                                     |
| `TURN_ALLOWED_PEERS`    | `[]string` |              | CIDR ranges               | Private ranges relays may reach anyway (e.g. `10.0.0.0/8`), comma-separated                    |
| `TURN_USER_ALLOCATIONS` | `int`      | `10`         | `min=1`                   | Relays a user holds at once                                                                    |
