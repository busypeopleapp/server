# turn

The STUN/TURN server of calls, on `pion/turn`. Devices use it to find their public address (STUN) and, when they cannot reach the SFU directly (strict NATs, firewalls that only let TCP or TLS out), to relay their media through it (TURN). It accepts only the short-lived credentials the API hands out with each call. The code is in [`internal/pkg/turn`](../../internal/pkg/turn/README.md).

Calls work without it for most people: the SFU has a public address. Run it for people behind strict firewalls, typically on corporate networks.

## How it fits

| Part        | Role                                                                                                                                     |
|-------------|------------------------------------------------------------------------------------------------------------------------------------------|
| API server  | Hands each device joining a call the STUN and TURN addresses of `calls.ice_urls`, with TURN credentials derived from `calls.turn_secret` |
| Browser     | Gives them to its peer connections, which relay through TURN when nothing else gets through                                              |
| TURN server | Checks the credentials with the same secret, and relays between the browser and the SFU                                                  |

Credentials last as long as the call's room token (1 h): the username is `<expiry unix time>:<user id>`, the password the base64 HMAC-SHA1 of the username with `calls.turn_secret` (the TURN REST scheme, coturn's `use-auth-secret`). The TURN server stores nothing.

## Running it

1. Pick a secret and set the instance setting `calls.turn_secret` (category `chats`, sensitive). Without it, the API hands out no TURN credentials and the TURN server refuses everyone.
2. Run `cmd/turn` with the same database, Redis, RabbitMQ and `SETTINGS_KEY` environment as the API (it reads the instance settings), plus `TURN_PUBLIC_IP`, the host's public address. Each release ships it as the image `$CI_REGISTRY_IMAGE/turn:<tag>`, and as `turn-<os>-<arch>` binaries next to the server's (see [the images](../../deployments/compose/README.md#the-images)).
3. Open, on the host and in its firewall:
   - `3478` UDP and TCP (`TURN_LISTEN`): STUN and TURN;
   - `5349` TCP (`TURN_TLS_LISTEN`) for TURN over TLS, when a certificate is set;
   - the relay range, UDP `51000` to `51999` by default (`TURN_RELAY_PORT_MIN` to `TURN_RELAY_PORT_MAX`).

   With Docker, publish them all, or use host networking: publishing a thousand ports is slow.
4. Set the instance setting `calls.ice_urls` to the addresses browsers should use, comma-separated, for example:

   ```
   stun:turn.example.com:3478,turn:turn.example.com:3478?transport=udp,turn:turn.example.com:3478?transport=tcp,turns:turn.example.com:5349?transport=tcp
   ```

   The SFU uses the STUN ones to find its own public address.

### TURN over TLS

Firewalls that only let HTTPS out need `turns:`. Set `TURN_TLS_CERT_FILE` and `TURN_TLS_KEY_FILE` to a certificate of the name in `calls.ice_urls` (PEM, the certificate with its chain, and its key). It is read again when its files change, so renewals need no restart. To get through the strictest firewalls, serve it on `443` (`TURN_TLS_LISTEN=:443`) on an address of its own, since a web server usually holds `443`.

### Behind a NAT, next to the SFU

- In a container, or on a cloud VM with a private address and a 1:1 NAT, `TURN_PUBLIC_IP` is the public address; relays listen on `TURN_RELAY_ADDRESS` (all addresses by default).
- Relays only reach public addresses. When the SFU is on a private network next to the TURN server (and browsers reach it through TURN), allow that network: `TURN_ALLOWED_PEERS=10.0.0.0/8`. An SFU on the same host with a public address needs nothing.
- The relay range must not overlap the SFU's UDP range when both run on one host (`50000` to `50999` by default for the SFU).

## Scaling

- **Bandwidth is the limit.** A relayed device costs the TURN server its media twice (in and out). Most devices never relay.
- **Ports.** Each relay takes one port of the range: the default 1000 ports serve about 1000 relayed devices at once. A user holds at most `TURN_USER_ALLOCATIONS` (10) relays.
- **Several TURN servers** work: list them all in `calls.ice_urls`, sharing the secret. Browsers pick among them.
- **Restarts** drop the relays in progress: browsers restart ICE and relay again, or reach the SFU another way.

## Configuration

The variables are in [the package's README](../../internal/pkg/turn/README.md#configuration). Its metrics are served on the instance setting `metrics.turn_listen` (see the [exporter](../../internal/pkg/metrics/exporter/README.md)).

| Setting (`chats` category) | Use                                                                                      |
|----------------------------|------------------------------------------------------------------------------------------|
| `calls.ice_urls`           | STUN and TURN addresses handed to browsers, comma-separated (`stun:`, `turn:`, `turns:`) |
| `calls.turn_secret`        | Shared secret of the credentials, read by the API and the TURN server                    |

It receives only the settings channel of the broker, for changes of the settings. It logs relays refused for a reached quota, never media, with `server: turn` ([log](../../internal/pkg/log/README.md#server)).
