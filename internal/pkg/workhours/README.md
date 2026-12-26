# workhours

Working days and hours of workspaces, and what their admins refuse outside of them: calendar events, calls, writing in chats. Members on the exempt list are never refused. Served over REST by the [workspaces resource](../rest/resources/workspaces/README.md) (`/workspaces/work-hours`).

## Working hours

| Part                 | Where                                                                                                                           | Default                         |
|----------------------|---------------------------------------------------------------------------------------------------------------------------------|---------------------------------|
| Schedule             | `workspaces_work_hours` (set or not), a row per working range in `workspaces_work_hours_ranges` (ISO day, `TIME` start and end) | Monday to Friday, 8:00 to 20:00 |
| Time zone            | workspace setting `workspace.time_zone` (IANA)                                                                                  | `UTC`                           |
| Calendar restriction | workspace setting `workhours.restrict_calendar`                                                                                 | off                             |
| Calls restriction    | workspace setting `workhours.restrict_calls`                                                                                    | off                             |
| Chat restriction     | workspace setting `workhours.restrict_chat`                                                                                     | off                             |
| Exempt members       | `workspaces_work_hours_exempt`                                                                                                  | none                            |

A [`Schedule`](schedule.go) holds, for each week day, its working ranges of local time: several a day (`08:00`–`12:00` and `14:00`–`20:00`), in order and apart, at most [`MaxRangesPerDay`](schedule.go) (6), `24:00` ending one at midnight. A day without ranges is not worked. Over REST and in the cache, it reads `{"monday": [{"start": "08:00", "end": "12:00"}, ...], ...}` (`ErrInvalidSchedule` otherwise); in the database, each range is a row, the workspace having set its schedule a row of `workspaces_work_hours` (none: the default).

`Get` returns all of it. `Set` (workspace admins) replaces the schedule and the exempt members, who must be active members (`ErrInvalidExempt`), recorded in the admin log; the time zone and the restrictions change with the workspace settings. The schedule and exempt members are cached for one minute; `Set` drops the entry.

Holidays and days off are not handled yet.

## Time zones and days

`Location` is a member's time zone: their profile's, else the workspace's (`workspace.time_zone`), else UTC. `LocationOr` also takes a fallback, for someone who may have no time zone yet, such as a person invited: it replaces the default when the workspace never set its time zone, while UTC chosen by the workspace stays UTC (the setting is registered with `KeepDefault`, so that choice is stored). `Day` and `Week` give the start of a moment's day (or week, from a first day) in a time zone, and of the next one; a day lasts 23 or 25 hours across a change of time.

## Restrictions

When a feature is restricted and the member is not exempt (workspace admins included), outside working hours (read in the workspace's time zone) it is refused with `ErrOutsideWorkHours`, a `403` of type `OutsideWorkHours` over REST:

| Feature    | Checked by                 | Refused                                                                                                                                                                                                                 |
|------------|----------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Calendar` | `CheckEvent`, by calendars | Creating an event, or changing its times, unless it lies within one working range of its day; all-day events and events over several local days are always allowed. For a series, only its first occurrence is checked. |
| `Calls`    | `Check`, by chats          | Starting or joining a call; calls going on are not ended                                                                                                                                                                |
| `Chat`     | `Check`, by chats          | Writing in chats, private ones included: messages, edits, deletions, reactions, poll votes, options and closing, pins. Reading stays open.                                                                              |

Events, calls and messages from before a restriction are kept.

## Errors

| Error                 | When                                                      |
|-----------------------|-----------------------------------------------------------|
| `ErrOutsideWorkHours` | A restricted feature outside working hours                |
| `ErrInvalidSchedule`  | A range not `HH:MM`–`HH:MM`, empty, overlapping, too many |
| `ErrInvalidExempt`    | Exempt members who are not active members                 |

## Dependencies

| Interface           | Provider                                              | Use                                     |
|---------------------|-------------------------------------------------------|-----------------------------------------|
| `WorkspaceSettings` | [`workspacesettings`](../workspacesettings/README.md) | Time zone and restrictions              |
| `Workspaces`        | [`workspaces`](../workspaces/README.md)               | Exempt members are active members       |
| `AdminLogs`         | [`adminlogs`](../adminlogs/README.md)                 | Changes of the working hours            |
| `cachestore.Storer` | [`cachestore`](../cachestore/README.md)               | Schedule and exempt members, one minute |
| `db.Handler`        | [`db`](../db/README.md)                               | `workspaces_work_hours`, `..._exempt`     |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_workhours_refusals_...`).

| Metric  | Type    | Labels    | Description                                                           |
|---------|---------|-----------|-----------------------------------------------------------------------|
| `total` | counter | `feature` | Requests refused outside working hours: `calendar`, `calls` or `chat` |

## fx integration

```go
fx.New(
    workhours.Module,
    // ...
)
```
