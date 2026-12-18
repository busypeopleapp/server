# caldav

Serves the members' calendars to calendar apps (Apple Calendar, Thunderbird, DAVx5...) over CalDAV ([RFC 4791](https://www.rfc-editor.org/rfc/rfc4791)), read-only, with sync ([RFC 6578](https://www.rfc-editor.org/rfc/rfc6578)). What a member reads, and how, is decided by [calendars](../calendars/README.md#caldav); this package speaks the protocol.

## Serving

The API server serves it at `/dav`, outside its REST pipeline ([`Server.AddRawPrefix`](../rest/README.md)): CalDAV clients sign in with Basic credentials and send their own `OPTIONS`. `/.well-known/caldav` ([RFC 6764](https://www.rfc-editor.org/rfc/rfc6764)) redirects there.

An account is a member of one workspace: user name their email (any case), password one of their [app passwords](../calendars/README.md#caldav). Wrong or missing credentials get `401` with a Basic challenge, and so does an account of a workspace that turned calendars off, that turned their sync off or whose plan does not include it (`calendars.sync`), or that is [locked](../workspaces/README.md#states) (a read-only one is still served: CalDAV only reads).

| Path                                         | Resource                                                     |
|----------------------------------------------|--------------------------------------------------------------|
| `/dav/`                                      | Root: tells the principal (`current-user-principal`)         |
| `/dav/principals/{user}/`                    | The member: `calendar-home-set`, `calendar-user-address-set` |
| `/dav/calendars/{user}/`                     | Their calendars                                              |
| `/dav/calendars/{user}/{calendar}/`          | A calendar, or a project's (`project-{id}`)                  |
| `/dav/calendars/{user}/{calendar}/{uid}.ics` | An event or series, with its changed occurrences             |

Paths of another member, and calendars not of the account, are `404`.

## Methods

| Method        | Served                                                                                                           |
|---------------|------------------------------------------------------------------------------------------------------------------|
| `OPTIONS`     | `DAV: 1, 3, calendar-access`, without credentials                                                                |
| `PROPFIND`    | Depth 0 or 1 (infinity reads as 1); named properties, or all of them (but `calendar-data`)                       |
| `REPORT`      | `calendar-multiget`, `calendar-query` (every object, unfiltered: a superset of what is asked), `sync-collection` |
| `GET`, `HEAD` | An object, as `text/calendar`, with its `ETag` (`If-None-Match` gives `304`)                                     |
| anything else | `403` `need-privileges`: read-only (`current-user-privilege-set` is read only)                                   |

Calendars have `displayname`, `calendar-color` (Apple), `getctag` (calendarserver), `sync-token`, `supported-calendar-component-set` (`VEVENT`) and `supported-report-set`. A `sync-collection` without token returns every object; with one, the objects changed or added since and the names of those gone (`404`); with a token the server does not know (anymore), `403` `valid-sync-token`, and the client syncs in full.

Each request reads a calendar once ([`DavSnapshot`](../calendars/dav.go)), whatever it asks of it.

## Metrics

CalDAV is served before the REST router, so the [REST metrics](../rest/README.md#metrics) do not measure it: its requests are, in [metrics.go](metrics.go) (`bp_caldav_requests_...`).

| Metric                   | Type      | Labels             | Description                                                                                            |
|--------------------------|-----------|--------------------|--------------------------------------------------------------------------------------------------------|
| `total`                  | counter   | `method`, `status` | Requests answered, by method (`OPTIONS`, `GET`, `HEAD`, `PROPFIND`, `REPORT`, `other`) and HTTP status |
| `duration_seconds`       | histogram | `method`           | Time to answer a request                                                                               |
| `sign_in_failures_total` | counter   |                    | Sign-ins refused for a wrong email or app password (a request without credentials is not one)          |
| `syncs_total`            | counter   | `result`           | Sync-collection reports: `full` (everything), `incremental` (changes since a token) or `invalid_token` |

## Dependencies

| Interface     | Provider                              | Use                                                     |
|---------------|---------------------------------------|---------------------------------------------------------|
| `Calendars`   | [`calendars`](../calendars/README.md) | Sign-in, the account's calendars, snapshots and changes |
| `*zap.Logger` | -                                     | Failures                                                |

## fx integration

```go
fx.New(
    caldav.Module, // serves /dav and /.well-known/caldav from the REST server
    // ...
)
```
