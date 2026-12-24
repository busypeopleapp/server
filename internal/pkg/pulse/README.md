# pulse

What changed in a workspace, for its Pulse page. Served over REST by the [workspaces resource](../rest/resources/workspaces/README.md) (`/workspaces/activity`); Pulse's figures are gathered by the [home resource](../rest/resources/home/README.md).

## Feed

`Feed` lists the latest events of a workspace a viewer may see, newest first, after `Since` when set, with their total, in one query (`SelectWorkspaceActivity`) besides the viewer's access to pages:

| Type                  | From                                                              | Seen in                                |
|-----------------------|-------------------------------------------------------------------|----------------------------------------|
| `task.created`        | project activity `task`/`create`                                  | projects the viewer is a member of     |
| `task.completed`      | project activity `task`/`complete`                                | idem                                   |
| `task.closed`         | project activity `task`/`close`                                   | idem                                   |
| `task.reopened`       | project activity `task`/`complete` or `close` detailed `reopened` | idem                                   |
| `sprint.started`      | project activity `sprint`/`create` (closing a sprint)             | idem                                   |
| `sprint.closed`       | project activity `sprint`/`complete`                              | idem                                   |
| `milestone.completed` | project activity `milestone`/`complete`, not `reopened`           | idem                                   |
| `page.created`        | `documents` (pages)                                               | pages the viewer can open, not trashed |
| `page.published`      | `documents_approvals`, `documents_guests_approvals` (`approved`)  | idem                                   |
| `member.joined`       | `users_workspaces.added_on` (active members)                      | everyone                               |

Top-level tasks only, still there. Each event names its actor, its project (none outside projects) and its target: a task (with its number), a sprint (its number), a milestone, a page or a member (their display name: nickname, when the workspace uses them (`workspace.nicknames`), else first and last names, else email). What a member did in projects before their data was [erased](../erasures/README.md) has no actor any more. An approval by someone from outside the workspace has none either, but `Guest`, their name: never their address. An approval and a member joining have no id of their own: theirs is a version 7 UUID made from what identifies them, the same at each read.

Each page of each viewer's feed is cached 30 seconds (`FeedCacheTTL`): Pulse is read often, and may lag that much.

## Dependencies

| Interface           | Provider                                | Use                           |
|---------------------|-----------------------------------------|-------------------------------|
| `Documents`         | [`documents`](../documents/README.md)   | Which pages the viewer sees   |
| `cachestore.Storer` | [`cachestore`](../cachestore/README.md) | Pages of the feed, 30 seconds |
| `db.Handler`        | [`db`](../db/README.md)                 | The events                    |
