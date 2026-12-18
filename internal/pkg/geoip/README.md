# geoip

Locates IP addresses (country, region, city) from a MaxMind-format (MMDB) database. The database is kept in the instance's default storage, downloaded weekly by one instance, and loaded in memory by every instance.

## Overview

Sessions are located once, when they are signed in: `Lookup` gives the country (ISO 3166-1 alpha-2 code), the region and the city of a public address, in English. Unknown parts are empty. Nothing fails without a database: addresses are simply not located.

```go
loc, ok := geo.Lookup(net.ParseIP("81.2.69.160"))
// loc: {Country: "GB", Region: "England", City: "London"}, ok: true
```

`Lookup` answers `false` for a nil, private, loopback, link-local, multicast or unspecified address, when no database is loaded, and when the database does not know the address's country. `Public(ip)` tells the first case apart.

## Sources

| Source                                                              | When                                                           | Gives                                     |
|---------------------------------------------------------------------|----------------------------------------------------------------|-------------------------------------------|
| [Geoacumen Country](https://github.com/geoacumen/geoacumen-country) | Default: account ID or license key empty                       | Country only (Apache-2.0, no attribution) |
| MaxMind                                                             | `geoip.maxmind_account_id` and `geoip.maxmind_license_key` set | Country, region and city (City editions)  |

- Geoacumen is downloaded from `raw.githubusercontent.com` with `If-None-Match` on the stored ETag: an unchanged file answers `304`.
- MaxMind is downloaded from `https://download.maxmind.com/geoip/databases/<edition>/download?suffix=tar.gz` with HTTP Basic auth (account ID, license key). A `HEAD` first compares `Last-Modified` with the stored version (it does not count against MaxMind's download limits); the `GET` follows the redirect to MaxMind's storage, and the `.mmdb` file is taken from the archive.

## How it works

1. **Start** -- shortly after start (`StartDelay`), each instance loads `geoip/current.mmdb` from the default storage, then checks for an update.
2. **Update check** -- every hour (every minute while no database is loaded), `Update` takes the `geoip.update` advisory lock: one instance at a time checks, the others skip. A download is due when nothing is stored, when the settings ask for another source or edition, or when the last successful check is a week old.
3. **Validation** -- a downloaded file must open as a MaxMind DB (format version 2) whose records can be read. A bad file, an HTTP error or a `429` keeps the database in use; the next check tries again.
4. **Storage** -- the file goes to `geoip/current.mmdb` in the default storage, and `geoip/current.json` records the source, edition, version (ETag or `Last-Modified`) and the date of the check.
5. **Reload** -- the instance that downloaded loads the new file at once, and publishes `GeoIPUpdated` on the settings channel (fanout, in the lock's transaction): every instance reloads the file from the default storage.
6. **Settings change** -- a `SettingUpdated` message for a `geoip.*` key triggers a check at once: switching to or from MaxMind, or to another edition, downloads without waiting for the week.

Without a default storage (`storage.ErrNoDefaultStorage`), nothing is located and both the load and the update are retried at the next check; a debug log says why. When the default storage changes, the file is missing from the new one, so the next check downloads it again.

## Handler interface

| Method          | Description                                                                                      |
|-----------------|--------------------------------------------------------------------------------------------------|
| `Lookup`        | Locates an IP address: `(Location, bool)`                                                        |
| `Loaded`        | Whether a database is loaded                                                                     |
| `Reload`        | Loads the stored database (`ErrNoDatabase` when none is stored)                                  |
| `Update`        | Downloads the database when due, under the advisory lock; `false` when another instance holds it |
| `Start`, `Stop` | Run and stop the background loop (done by the fx hooks)                                          |
| `Trigger`       | Asks the loop to check for an update now                                                         |
| `TriggerReload` | Asks the loop to reload the stored database now, then to check for an update                     |

## Settings

| Key                         | Type   | Default          | Description                                                                        |
|-----------------------------|--------|------------------|------------------------------------------------------------------------------------|
| `geoip.maxmind_account_id`  | string | `""`             | MaxMind account ID; with the license key, MaxMind is used instead of Geoacumen     |
| `geoip.maxmind_license_key` | string | `""` (sensitive) | MaxMind license key (encrypted at rest)                                            |
| `geoip.maxmind_edition_id`  | string | `GeoLite2-City`  | MaxMind edition downloaded (`GeoLite2-City`, `GeoLite2-Country`, `GeoIP2-City`...) |

Left empty, the account ID and license key make the free, country-only Geoacumen database used.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_geoip_database_...`).

| Metric                 | Type    | Labels             | Description                                                                                                                                        |
|------------------------|---------|--------------------|----------------------------------------------------------------------------------------------------------------------------------------------------|
| `updates_total`        | counter | `source`, `result` | Update checks, by source (`geoacumen` or `maxmind`) and result: `updated`, `unchanged`, `http_error`, `rate_limited`, `invalid` or `storage_error` |
| `last_success_seconds` | gauge   |                    | Unix time of the last check that succeeded (`updated` or `unchanged`), on the instance that ran it                                                 |
| `loaded`               | gauge   | `source`           | 1 for the source of the database loaded on this instance, 0 for the other                                                                          |

## Dependencies

| Dependency                          | Description                                                        |
|-------------------------------------|--------------------------------------------------------------------|
| [`Broker`](../broker/README.md)     | Announces new databases, listens to them and to `geoip.*` settings |
| [`Settings`](../settings/README.md) | The MaxMind account and edition                                    |
| [`Storage`](../storage/README.md)   | The default storage, where the database is kept                    |
| [`db.Handler`](../db/README.md)     | The `geoip.update` advisory lock                                   |
| `*zap.Logger`                       | Structured logging                                                 |

## fx integration

```go
fx.New(
    geoip.Module,
    // ...
)
```

The module provides `DefaultOptions` (download addresses, weekly interval) and the instance. Its `OnStart` hook registers the broker handlers and starts the background loop; `OnStop` unregisters them and stops the loop.
