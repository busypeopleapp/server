# turn

The STUN/TURN server of calls, on `pion/turn`. Devices use it to find their public address (STUN) and, when they cannot reach the SFU directly (strict NATs, firewalls that only let TCP or TLS out), to relay their media through it (TURN). It accepts only the short-lived credentials the API hands out with each call. The code is in [`internal/pkg/turn`](../../internal/pkg/turn/README.md).

Calls work without it for most people: the SFU has a public address. Run it for people behind strict firewalls, typically on corporate networks.

## How it fits

| Part        | Role                                                                                                       |
|-------------|------------------------------------------------------------------------------------------------------------|
| API server  | Hands each device joining a call the STUN servers, two TURN servers at most, and TURN credentials          |
| Browser     | Gives them to its peer connections, which relay through TURN when nothing else gets through                |
| TURN server | Checks the credentials with the keys the API gives it, and relays between the browser and the SFU          |

The credentials follow the TURN REST scheme: the username holds their expiry and the user, and the password is the username's HMAC-SHA1. They last as long as the call's room token (1 h, 10 min for guests), to open a relay; an open relay goes on until the end of the call. The TURN server stores nothing.

It needs no database, Redis, RabbitMQ or `SETTINGS_KEY`: it opens one connection to the API, the [control channel](../../internal/pkg/callcontrol/README.md), which gives it the keys. While that connection is cut, it goes on with those it has. Started while the API is down, it opens no relay until it reaches it.

### The key of the credentials

| Setting `calls.turn_secret` | Key                                                                                                                          |
|-----------------------------|------------------------------------------------------------------------------------------------------------------------------|
| Empty (the default)         | The API creates it, and replaces it every 90 days or on request (`POST /calls/keys/turn/rotate`), without cutting the relays |
| Set                         | That secret, which never changes by itself. Use it to share it with other TURN servers, such as coturn (`use-auth-secret`)   |

Changing this setting, or clearing it, ends the open relays within 10 minutes: those devices must find another path, or join again.

## Running it

1. Register the server as an instance administrator: `POST /calls/nodes` with its kind (`turn`), a name, its addresses (`turn_urls`) and its capacity in relays (see [callnodes](../../internal/pkg/rest/resources/callnodes/README.md)). The answer has its key, shown once. A new instance can register it with `INIT_CALLS_NODES` instead (see [initialization](../../internal/pkg/initialization/README.md)).
2. Run `cmd/turn` with `TURN_CONTROL_URL`, the public address of the API, `TURN_CONTROL_KEY`, that key, and `TURN_PUBLIC_IP`, the host's public address. Each release ships it as the image `$CI_REGISTRY_IMAGE/turn:<tag>`, and as `turn-<os>-<arch>` binaries next to the server's (see [the images](../../deployments/compose/README.md#the-images)).
3. Open, on the host and in its firewall:
   - `3478` UDP and TCP (`TURN_LISTEN`): STUN and TURN;
   - `5349` TCP (`TURN_TLS_LISTEN`) for TURN over TLS, when a certificate is set;
   - the relay range, UDP `51000` to `51999` by default (`TURN_RELAY_PORT_MIN` to `TURN_RELAY_PORT_MAX`).

   With Docker, publish them all, or use host networking: publishing a thousand ports is slow.
4. Add its STUN address to the instance setting `calls.ice_urls` (comma-separated), for example `stun:turn.example.com:3478`. The SFU uses it too, to find its own public address, unless `SFU_PUBLIC_IPS` gives it.

Its `turn_urls` are the addresses browsers relay through, for example:

```json
["turn:turn.example.com:3478?transport=udp", "turn:turn.example.com:3478?transport=tcp", "turns:turn.example.com:5349?transport=tcp"]
```

Do not list them in `calls.ice_urls`. The `turn:` and `turns:` addresses there are for TURN servers that are not registered, such as coturn: devices get them only while no registered one is active and up. Those servers need `calls.turn_secret`.

### TURN over TLS

Firewalls that only let HTTPS out need `turns:`. Set `TURN_TLS_CERT_FILE` and `TURN_TLS_KEY_FILE` to a certificate of the name in its `turn_urls` (PEM, the certificate with its chain, and its key). It is read again when its files change, so renewals need no restart. To get through the strictest firewalls, serve it on `443` (`TURN_TLS_LISTEN=:443`) on an address of its own, since a web server usually holds `443`.

### Behind a NAT, next to the SFU

- In a container, or on a cloud VM with a private address and a 1:1 NAT, `TURN_PUBLIC_IP` is the public address; relays listen on `TURN_RELAY_ADDRESS` (all addresses by default).
- Relays only reach public addresses. When the SFU is on a private network next to the TURN server (and browsers reach it through TURN), allow that network: `TURN_ALLOWED_PEERS=10.0.0.0/8`. An SFU on the same host with a public address needs nothing.
- The relay range must not overlap the SFU's UDP range when both run on one host (`50000` to `50999` by default for the SFU).

## Scaling

- **Bandwidth is the limit.** A relayed device costs the TURN server its media twice (in and out). Most devices never relay.
- **Ports.** Each relay takes one port of the range: the default 1000 ports serve about 1000 relayed devices at once. A user holds at most `TURN_USER_ALLOCATIONS` (10) relays.
- **Several TURN servers** share the load: each device gets the two least loaded of those active and up (open relays over capacity). Browsers may open relays on both; the second is there if the first fails.
- **Restarts** drop the relays in progress: browsers restart ICE and relay again, or reach the SFU another way.

Its `capacity` is in relays. Set it to the lowest of its relay ports and what its bandwidth allows.

### When to add or remove one

| Signal                                                            | Action                                  |
|-------------------------------------------------------------------|-----------------------------------------|
| Relays over 70 % of the capacity of all servers, at daily peak    | Add a TURN server                       |
| Bandwidth out of a server over 80 % of its link                   | Lower its `capacity`, or add one        |
| The others would carry the peak under 50 %, for two weeks         | Remove a TURN server                    |

- **To add one**, follow the [steps above](#running-it) with a name, addresses and a key of its own. Devices that join a call once it is up can get it.
- **To remove one**, set its state to `draining`: devices that join from then on do not get it. Wait until `in_use` is false (a minute at least, then no relay left), stop it, then delete it. The API replaces the key of the credentials, which this server knew, without cutting the relays of the others. With `calls.turn_secret` set, nothing is replaced: change that secret if the server is not trusted any more.
- Stopping one early is less serious than for an SFU: its devices lose their media until the browser finds another path.

## Upgrading from a shared database

Until v1.11, `cmd/turn` read the database, the cache and the broker of the API. Relays going on end with the upgrade:

1. Upgrade the API servers, with their migrations.
2. Register the TURN server ([step 1 above](#running-it)). Its `turn:` and `turns:` addresses move from `calls.ice_urls` to its `turn_urls`; keep the `stun:` ones there.
3. Start the new `cmd/turn` with `TURN_CONTROL_URL` and `TURN_CONTROL_KEY`. Remove its database, Redis, RabbitMQ and `SETTINGS_KEY` variables: it no longer reads them.
4. Later, outside busy hours, clear `calls.turn_secret` to let the API manage the key. Keep it if another TURN server, such as coturn, uses it.

## Configuration

The variables are in [the package's README](../../internal/pkg/turn/README.md#configuration). Its metrics are served on the instance setting `metrics.turn_listen`, or on `TURN_METRICS_LISTEN` (see the [exporter](../../internal/pkg/metrics/exporter/README.md)).

| Setting (`chats` category) | Use                                                                                      |
|----------------------------|------------------------------------------------------------------------------------------|
| `calls.ice_urls`           | STUN addresses, and those of TURN servers that are not registered, comma-separated       |
| `calls.turn_secret`        | Secret shared with other TURN servers; empty, the API manages the key                    |

It logs relays refused for a reached quota, never media, with `server: turn` ([log](../../internal/pkg/log/README.md#server)).
