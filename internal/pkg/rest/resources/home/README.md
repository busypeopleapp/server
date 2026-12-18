# home

The workspace Home and Pulse for the Rest server: figures gathered from several domains, one call each, for pages loaded often. Everything is scoped to the session workspace (`x-busypeople-workspace`) and the caller.

## Endpoints

| Method | Path            | Auth                                                                  | Status | Description                                                                                                                                               |
|--------|-----------------|-----------------------------------------------------------------------|--------|-----------------------------------------------------------------------------------------------------------------------------------------------------------|
| GET    | `/home/summary` | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | What needs me today, counted: `invitations`, `reviews_due`, `tasks_overdue`, `tasks_due_today`, `mentions`, `reminders_due`, `notifications_unread`       |
| GET    | `/home/team`    | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Who I work with: my `groups` and my `projects` not archived, by name, with their members, and the `people` of both                                        |
| GET    | `/home/pulse`   | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Pulse figures: `open_tasks`, `done_this_week`, `reviews_waiting`, `events_this_week`, and my 10 most recently active `projects` with their current sprint |

## Summary

Each count is read the way its own route counts it, in parallel, one query each:

| Field                              | Read by                                                           | As                                                                 |
|------------------------------------|-------------------------------------------------------------------|--------------------------------------------------------------------|
| `invitations`                      | [`calendars`](../../../calendars/README.md) `PendingInvitations`  | the invitations list, unanswered, 180 days back to 366 ahead       |
| `reviews_due`                      | [`documents`](../../../documents/README.md) `Counts`              | pages I review and can open whose review date came (my local date) |
| `tasks_overdue`, `tasks_due_today` | [`projects`](../../../projects/README.md) `MyDueTasks`            | `GET /projects/tasks/mine`, by my day                              |
| `mentions`                         | [`chats`](../../../chats/README.md) `UnreadMentions`              | `GET /chats/sync`, muted chats left out                            |
| `reminders_due`                    | [`documents`](../../../documents/README.md) `Counts`              | `GET /documents/reminders/count?state=overdue`                     |
| `notifications_unread`             | [`notifications`](../../../notifications/README.md) `UnreadCount` | `GET /notifications/unread_count`                                  |

"Today" is the caller's day: their profile time zone, else the workspace's (`workspace.time_zone`), else UTC ([`workhours`](../../../workhours/README.md) `Location`). Calendars or chats off count 0.

## Pulse

Over the caller's projects not archived: open tasks (neither completed nor archived, sub-tasks included) and tasks completed this week; the week starts on Monday in the caller's time zone, until members and workspaces choose their first day. `reviews_waiting` are the pages in review the caller can open; `events_this_week` the caller's calendar occurrences as `GET /calendars/stats` counts them (0 when calendars are off). `projects` are the 10 most recently active (latest activity, else last change), each with its current sprint (null while sprints are off) and its open tasks.

The figures of each caller are cached 30 seconds (`PulseCacheTTL`).

## Team

`groups` are the groups I am in, `projects` my projects not archived, both by name; each has `members_count` (its active members) and `members`, up to 100 by name. `people` are the distinct members of both, me left out, those sharing the most groups and projects first, then by name, at most 20. Members are summaries as `GET /workspaces/members_batch` gives them, read at once ([`workspaces`](../../../workspaces/README.md) `Team`).

`GET /home/start-here`, what I read first, is served by the [documents resource](../documents/README.md#pages-to-read-first).

## Dependencies

| Interface           | Provider                                            | Use                                            |
|---------------------|-----------------------------------------------------|------------------------------------------------|
| `Projects`          | [`projects`](../../../projects/README.md)           | Due tasks, projects figures                    |
| `Calendars`         | [`calendars`](../../../calendars/README.md)         | Unanswered invitations, the week's occurrences |
| `Chats`             | [`chats`](../../../chats/README.md)                 | Unread mentions                                |
| `Documents`         | [`documents`](../../../documents/README.md)         | Reviews, reminders, pages in review            |
| `Notifications`     | [`notifications`](../../../notifications/README.md) | Unread notifications                           |
| `WorkHours`         | [`workhours`](../../../workhours/README.md)         | The caller's time zone                         |
| `Workspaces`        | [`workspaces`](../../../workspaces/README.md)       | The caller's team                              |
| `cachestore.Storer` | [`cachestore`](../../../cachestore/README.md)       | Pulse figures, 30 seconds                      |
