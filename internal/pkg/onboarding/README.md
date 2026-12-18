# onboarding

The "Get set up" checklist of each member in each workspace. Served over REST by the [users resource](../rest/resources/users/README.md) (`/users/me/onboarding`).

## Steps

In order. A step is done from what the member did, read live by one query (`SelectOnboarding`), never stored; but `calls` and `palette`, which the server cannot read: the client reports them (`reported`, `{step: done_at}`, [`ReportedSteps`](module.go)):

| Step           | Done when                                                                                                 | `done_at`                |
|----------------|-----------------------------------------------------------------------------------------------------------|--------------------------|
| `profile`      | their effective names (workspace-specific, else instance-level) have a first and last name, or a nickname when the workspace uses them (`workspace.nicknames`) | -                        |
| `time_zone`    | their profile has a time zone                                                                             | -                        |
| `encryption`   | they have an encryption identity and an active device                                                     | the first active device  |
| `calls`        | the client reports it (`Done`): camera, microphone and speaker are chosen in the browser                  | when reported            |
| `palette`      | the client reports it (`Done`): the member opened the command palette                                     | when reported            |
| `projects`     | they are a member of a project of the workspace; right away when it has none                              | the first project joined |
| `calendar_app` | they have a CalDAV app password or an `.ics` feed in the workspace; left out while calendars are off      | the first                |
| `hello`        | they wrote in a channel of the workspace that is not private (`chats_messages_author_index`)              | -                        |

A step is `done` (even skipped), `skipped`, or `todo`.

## State

Stored in `users_onboarding` (no row: a fresh checklist): the steps skipped (`{step: skipped_at}`), when it was dismissed and completed.

| State       | When                                                                                |
|-------------|-------------------------------------------------------------------------------------|
| `completed` | every step was done or skipped once: `completed_at` is set then (by `Get`) and kept |
| `dismissed` | dismissed and not completed                                                         |
| `active`    | otherwise                                                                           |

Members from before the checklist start completed, `completed_at` their join date (the migration `create_users_onboarding`); members who join after start active. Each workspace has its own checklist.

| Method    | Description                                                                                                                                                                           |
|-----------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Get`     | The checklist; records it completed the first time every step is done or skipped                                                                                                      |
| `Skip`    | Skips a step, or brings it back; `ErrUnknownStep` for another; a step done stays done                                                                                                 |
| `Dismiss` | Hides the checklist, or brings it back                                                                                                                                                |
| `Done`    | Records a step the client reports done: `calls` or `palette` (`ErrNotReported` otherwise)                                                                                             |
| `Reset`   | Starts the checklist over, as for a new member: skipped and reported steps, dismissal and completion are forgotten (its row deleted); completed at once when every step is done again |

## Dependencies

| Interface           | Provider                                              | Use                                       |
|---------------------|-------------------------------------------------------|-------------------------------------------|
| `WorkspaceSettings` | [`workspacesettings`](../workspacesettings/README.md) | `calendars.enabled`, for `calendar_app`   |
| `db.Handler`        | [`db`](../db/README.md)                               | `users_onboarding`, and the steps' tables |
