# appversions

The minimum version of each BusyPeople app an instance takes, so that an app too old for it tells its user to update it instead of failing on a changed API, or running on with a security bug the instance's admins want gone.

The apps name themselves on every request with the `X-BusyPeople-Client` header (`<kind>/<version>`, see [auth](../auth/README.md)). The [appversion middleware](../rest/middlewares/appversion/README.md) refuses the requests of an app older than the minimum of its kind with `426 AppUpdateRequired`; `GET /settings/public` tells the minimums in force in `app_min_versions` ([settings resource](../rest/resources/settings/README.md)).

## Minimums

The minimum in force of a kind is the higher of:

- **its floor**, in the code (`Floors`): the oldest version of the app the server still works with. Raise it when a change of the API breaks older apps. Empty for every kind for now;
- **its setting**, set by the instance's admins (see [Settings](#settings)).

A kind with neither has no minimum. The web app has none: the instance serves it itself.

`Check(ctx, header)` reads a header value and returns a `Refusal` (the kind and its minimum) when the app is older than the minimum of its kind. Never refused: no header, a kind without a minimum (`web`, an unknown kind), and a version that cannot be read (`dev`, a development build). A version is `major.minor.patch`, an optional `v` first, then an optional pre-release (`-rc.1`, which comes before its release) and build (`+…`, ignored).

`MinVersions(ctx)` returns the minimums in force, as `major.minor.patch`, by kind (the kinds without one left out).

The minimums are kept in memory: read again when a setting of the `apps` category changes (the `SettingUpdated` message of the [broker](../broker/README.md), on every server of the instance), and at least every minute. A setting that cannot be read counts as none, the floor still holds, and it is read again at the next call.

## Settings

The `apps` category, public (the apps read them before signing in), each empty by default (no minimum). A value must be a version, `1.2.3` with an optional `v`; anything else is refused.

| Key                        | Type   | Default | Public | Description                                         |
|----------------------------|--------|---------|--------|-----------------------------------------------------|
| `apps.desktop_min_version` | string | empty   | yes    | The oldest desktop app the instance takes           |
| `apps.android_min_version` | string | empty   | yes    | The oldest Android app the instance takes           |
| `apps.iphone_min_version`  | string | empty   | yes    | The oldest iPhone app the instance takes            |
| `apps.ipad_min_version`    | string | empty   | yes    | The oldest iPad app the instance takes              |
| `apps.cli_min_version`     | string | empty   | yes    | The oldest command line app (bp) the instance takes |

A change applies at once: the apps below the new minimum stop working until their users update them. They can still read the server's version and the public settings, and sign out.

## Dependencies

| Interface  | Provider                            |
|------------|-------------------------------------|
| `Settings` | [`settings`](../settings/README.md) |
| `Broker`   | [`broker`](../broker/README.md)     |
