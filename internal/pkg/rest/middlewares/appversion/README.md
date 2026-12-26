# appversion

The middleware refusing the requests of BusyPeople apps older than the instance's minimum version of them (see [appversions](../../../appversions/README.md)), so that an app tells its user to update it.

## Behavior

A request whose `X-BusyPeople-Client` header (`<kind>/<version>`, see [auth](../../../auth/README.md)) names an app older than the minimum of its kind is answered `426 AppUpdateRequired`, its `data` carrying the kind and the minimum:

```json
{
  "type": "AppUpdateRequired",
  "message": "This app is too old for this instance: update it",
  "data": {"app_kind": "desktop", "min_version": "1.2.0"}
}
```

Every route refuses them, the sign-in trade (`POST /sessions` with `code`) and the realtime ticket (`POST /realtime/ticket`) included, so an old app opens no session and no socket, except the routes registered with `route.WithAnyAppVersion()`, which an app needs to tell its user and to get out cleanly:

| Method   | Path                  | Why                                           |
|----------|-----------------------|-----------------------------------------------|
| `GET`    | `/monitoring/version` | The app checks the server's API               |
| `GET`    | `/settings/public`    | It reads `app_min_versions`, to tell its user |
| `GET`    | `/licences`           | Its licences page works in any version        |
| `DELETE` | `/sessions`           | It signs out                                  |

Routes are matched by name (their method and path): `DELETE /sessions` and `POST /sessions` share a path. Never refused: no header, a kind without a minimum (`web`, an unknown kind), and a version that cannot be read (`dev`).

It runs after the locale middleware (the error is translated) and before auth, so that an old app is told to update whatever the state of its session. The raw prefixes (MCP, CalDAV, the OAuth endpoints) are served before the router, without it. `rest.AddRoute` documents the `426` answer on every route but the exempt ones.

## Dependencies

| Interface | Provider                                        |
|-----------|-------------------------------------------------|
| `Checker` | [`appversions`](../../../appversions/README.md) |
