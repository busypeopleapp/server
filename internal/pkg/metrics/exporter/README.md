# metrics/exporter

Serves the [metrics](../README.md) to Prometheus (pull mode), from a server of its own in each binary: never on the public API. Off by default.

## Settings

[`exportersettings`](../exportersettings) reads them and gives them to this package, which reads nothing itself: the SFU and TURN servers get them from the API, over the [control channel](../../callcontrol/README.md). `SFU_METRICS_LISTEN` and `TURN_METRICS_LISTEN` replace the listen address on one server.

Instance settings, category `metrics`. A change applies right away: the server starts, moves or stops, and takes the new access rules and prefix, on every instance (they follow the settings channel).

| Key             | Type                          | Default | Description                                                                                                         |
|-----------------|-------------------------------|---------|---------------------------------------------------------------------------------------------------------------------|
| `enabled`       | bool                          | `false` | Serve the metrics. Refused while `server_listen` is empty                                                           |
| `server_listen` | `host:port`                   | empty   | Where each API server serves its metrics (e.g. `10.0.0.5:9100`, `:9100`). Cannot be cleared while metrics are on    |
| `sfu_listen`    | `host:port`                   | empty   | Where each SFU server serves its own; none when empty. An SFU embedded in the API server serves its metrics with it |
| `turn_listen`   | `host:port`                   | empty   | Where each TURN server serves its own; none when empty                                                              |
| `allowed_ips`   | IPs and CIDR, comma-separated | empty   | Who may read the metrics (e.g. `10.0.0.0/8, 192.168.1.7`); everyone when empty                                      |
| `token`         | text, sensitive               | empty   | A bearer token readers must give (`Authorization: Bearer ...`), at least 16 characters; none when empty             |
| `prefix`        | `[a-z][a-z0-9_]{0,31}`        | empty   | Starts our metrics' names: `toto` serves `toto_bp_...`; standard metrics keep their names                           |

## Serving

Each binary runs its own server on its listen address (`RoleServer` in the API server, `RoleSFU` in the SFU, `RoleTURN` in the TURN server), serving only `GET` (or `HEAD`) `/metrics`, in Prometheus's text format:

| Request                                                        | Answer                          |
|----------------------------------------------------------------|---------------------------------|
| Another path                                                   | `404`                           |
| Another method                                                 | `405`                           |
| From an address outside `allowed_ips`                          | `403`                           |
| Without the bearer token, or with another one, when one is set | `401` with a `Bearer` challenge |
| Otherwise                                                      | `200`, the metrics              |

The address checked is the connection's: `X-Forwarded-For` and similar headers are ignored, as the server is internal. The token is compared in constant time.

An address that cannot be listened on (taken, invalid) is logged as an error: the binary runs on without metrics, and the next settings change tries again. Settings that cannot be read when the binary starts are logged the same way.

## Dependencies

None for this package. Those of `exportersettings`:

| Interface  | Provider                               | Use                                  |
|------------|----------------------------------------|--------------------------------------|
| `Settings` | [`settings`](../../settings/README.md) | The metrics settings                 |
| `Broker`   | [`broker`](../../broker/README.md)     | Settings changes (`ChannelSettings`) |

## fx integration

```go
fx.New(
    exportersettings.Module(), // follows the instance settings
    // or exporter.Module(exporter.RoleSFU), configured with Apply
    // ...
)
```
