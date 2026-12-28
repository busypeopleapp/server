# exports

Exports of a member's data in a workspace (GDPR access and portability).

## Overview

A member exports their data from a workspace, in every workspace state, or an instance admin exports it on the member's written request (the archive is then the admin's). The routes are in the [exports resource](../rest/resources/exports/README.md). It is the companion of the [erasure](../erasures/README.md), which members are told to run after it.

### Request

`Request` runs in one transaction:

1. Checks the member (`SelectExportCheck`): `ErrNotMember` for someone with no membership (active or not).
2. Returns the same requester's export of that data still pending (`SelectPendingWorkspaceExport`), with `created` false, instead of starting another.
3. `ErrRateLimited` when that data was exported less than `RateLimit` (an hour) ago, failed exports left out.
4. Records the export in `workspaces_exports`, with the workspace's name and slug (the row outlives the workspace), and writes an instance admin's request to the admin log (`read` of `workspace_members`, the member's id only).

`List` returns a requester's exports not expired yet; `Get` and `Open` only the requester's (`ErrNoSuchExport` otherwise). `Open` opens a ready archive from its storage (`ErrUnavailable` when the storage cannot be read).

### Build

Every minute, on one server at a time (the `workspaces.exports` lock of `db.RunExclusive`), `BuildOnce` takes up to 5 pending exports, oldest first, and builds each on its own (`Build`):

1. Claims the export (`ClaimWorkspaceExport`): records in its row the storage and the path this attempt writes to, `exports/<workspace>/<export>-<random id>.zip`, and deletes what the previous attempt left there, if any.
2. Writes the archive (below) as a ZIP streamed to the storage as it is written (no temporary file): the workspace's storage, else the default one. It is not a `files` row: it does not count in the workspace's quota nor show in its files.
3. In one transaction, marks the export `ready` if its claim is still the last one (storage, size, `ready_at`, `expires_at` = `Lifetime`, 7 days, later) and tells the requester: a `workspace_export_ready` mail (when mailing is on) with a link to the web app's `/exports` page, and a `workspace.export_ready` notification while they are an active member of the workspace (`{"export": "<id>"}`; the digest emails read it as "Your data export is ready").

The lock is released if the connection holding it drops, which does not stop the build: another server can then build the same export. The claims keep the archive of a ready export safe from the slower one: each attempt writes to its own path and deletes only that one or an earlier claim's, never the ready one, and only the last to claim can mark the export ready. An attempt that finds the export taken over deletes its object and counts for nothing. When the commit that marks it ready fails, the export may be ready all the same (only the answer was lost): the object is kept, for the next attempt or the cleanup to delete if it is not.

Any other failed build is logged, its object deleted, and its attempt counted (`MarkWorkspaceExportAttemptFailed`): the next run tries again, until `MaxAttempts` (3); the export is then `failed` and its requester told the same way (`workspace_export_failed`, `workspace.export_failed`). A workspace deleted before the build fails it.

### Cleanup

Every hour, on one server at a time (`workspaces.exports.cleanup`), `CleanupOnce` deletes up to 100 archives past their expiry, object then row, and the failed exports older than `Lifetime`. An archive whose storage is unavailable waits for the next run; one whose storage was deleted goes with its row.

The archive is a copy its requester asked for: it is kept until it expires even when the member erases their data meanwhile or the workspace is deleted (the row keeps its storage and path). Deleting the member's or the requester's account deletes the row; its object is then left in the storage.

### The archive

Written in the requester's language and time zone, from the read database, items read 500 at a time when a list can be long. Other people are left out: no names, ids only where the member's own items reference them; chats, projects and pages keep their names, to place each item.

| File                   | Content                                                                                                                               |
|------------------------|---------------------------------------------------------------------------------------------------------------------------------------|
| `index.html`           | What the archive holds, with links and item counts; the workspace and the date                                                        |
| `README.txt`           | The same, as text                                                                                                                     |
| `profile.json`         | Account (email, locale, time zone), membership (position, admin, joined, picture), names (account and workspace), onboarding          |
| `groups.json`          | The groups they are in                                                                                                                |
| `projects.json`        | The projects they are in                                                                                                              |
| `messages.json`        | `chats` they are in, their `messages` (system ones left out) with attachments, the `reactions` and poll `votes` they gave             |
| `comments.json`        | Their comments on pages and tasks: the page or task, the thread's quote, the text of the latest version                               |
| `pages/`, `pages.json` | The pages they own or created, as HTML ([docexport](../docexport/README.md), with their images and live custom emoji), and their list |
| `tasks.json`           | The tasks they created or are assigned: project, status, milestone, dates, labels, description as text                                |
| `calendar.json`        | The `events` of their personal calendar and those they created, their `answers` to invitations                                        |
| `activity.json`        | Their project activity                                                                                                                |
| `notifications.json`   | The notifications they received                                                                                                       |
| `settings.json`        | Their preferences in the workspace: notification and chat emails, each chat's notifications, each calendar's display                  |
| `emoji.json`           | The custom emoji they added: shortcode, file (null once deleted), added and deleted dates                                             |
| `files/`               | The files they uploaded (ready ones) and their profile picture, as uploaded: `<id>-<name>`, the name made safe for every system       |

Rich text (comments, task descriptions) comes as plain text in the JSON, pages as HTML; the raw ProseMirror JSON is left out. Messages of end-to-end encrypted chats are on the member's devices only: the server holds ciphertext, which the archive leaves out (`"encrypted": true`, no text). Pages leave out the names of what they mention (people included), and show their Mermaid diagrams as source.

## Handler

| Method        | Description                                                                   |
|---------------|-------------------------------------------------------------------------------|
| `Request`     | Starts an export, or returns the pending one                                  |
| `List`        | A requester's exports not expired yet, latest first                           |
| `Get`         | One of a requester's exports                                                  |
| `Open`        | Opens one of a requester's ready archives to download it                      |
| `BuildOnce`   | Builds the pending exports, returns how many it built; exported for the tests |
| `Build`       | Builds one export's archive, marks it ready and tells its requester           |
| `CleanupOnce` | Deletes the expired archives and old failed exports; exported for the tests   |

| Error             | When                                                                                   |
|-------------------|----------------------------------------------------------------------------------------|
| `ErrNoSuchExport` | The export does not exist, is someone else's, or (to download) is not ready or expired |
| `ErrNotMember`    | The user has no membership in the workspace                                            |
| `ErrRateLimited`  | The member's data in the workspace was exported less than an hour ago                  |
| `ErrUnavailable`  | The archive's storage cannot be read                                                   |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_exports_<category>_...`).

| Metric                           | Type    | Labels | Description                                                                    |
|----------------------------------|---------|--------|--------------------------------------------------------------------------------|
| `exports_requested_total`        | counter |        | Exports of a member's data started                                             |
| `exports_ready_total`            | counter |        | Archives built                                                                 |
| `exports_attempt_failures_total` | counter |        | Archive builds that failed, retried by the next run until the attempts run out |
| `exports_failed_total`           | counter |        | Exports given up after their last attempt                                      |
| `exports_deleted_total`          | counter |        | Archives deleted once expired, and failed exports deleted                      |

## Dependencies

| Dependency                                    | Description                                                    |
|-----------------------------------------------|----------------------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)         | Records the exports instance admins request                    |
| [`Documents`](../documents/README.md)         | Reads the pages put in an archive                              |
| [`Files`](../files/README.md)                 | Reads the member's files and the pages' images                 |
| [`Mailing`](../mailing/README.md)             | Mails the requester when an archive is ready or failed         |
| [`Notifications`](../notifications/README.md) | Notifies the requester, while a member of the workspace        |
| [`Storage`](../storage/README.md)             | Keeps the archives                                             |
| [`Users`](../users/README.md)                 | Reads the requester, for the archive's and the mails' language |
| [`Workspaces`](../workspaces/README.md)       | Reads the workspace: its name, slug and storage                |
| [`db.Handler`](../db/README.md)               | The jobs' locks, the export rows and the archive's queries     |
| `*zap.Logger`                                 | Structured logging                                             |

## fx integration

```go
fx.New(
    exports.Module,
    // ...
)
```

The module starts the build job (every minute) and the cleanup (every hour) with the application and stops them with it. It is a server module (`serverModules` of [cmd/server](../../../cmd/server/README.md#modules)).
