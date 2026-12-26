# resources/notifications

REST endpoints of the caller's [notifications](../../../notifications/README.md) in the session workspace (`x-busypeople-workspace`).

## Endpoints

| Method | Path                          | Auth                                                                  | Status | Description                                                                                    |
|--------|-------------------------------|-----------------------------------------------------------------------|--------|------------------------------------------------------------------------------------------------|
| GET    | `/notifications?unread=`      | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | The caller's notifications, newest first, paginated                                            |
| GET    | `/notifications/unread_count` | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | How many are unread                                                                            |
| GET    | `/notifications/email`        | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | The caller's email digest preferences                                                          |
| PUT    | `/notifications/email`        | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Set them: `mode` (`daily`, `batched`, `off`), `daily_time` (`HH:MM`), `batched_per_day` (1–24) |
| POST   | `/notifications/read`         | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `200`  | Mark some read (`ids`, up to 200), or all when none                                            |

The email preferences answer `501 NoMailing` while the instance sends no emails (`mailing_enabled` false in `GET /settings/public`): clients then leave them out.

A notification is `{id, kind, data, actor?, created_at, read_at?}`: `kind` is what happened (`document.mention`, `calendar.invitation`, `calendar.answer`, `calendar.guest_waiting`, `call.bot_not_joined`, `reminder`, `task.assigned`, `workspace.export_ready`...), `data` what it concerns, as identifiers to resolve through the API. A `notification` realtime frame (`{kind}`) tells the member live; clients then refresh the count and the list.

## Dependencies

| Dependency                                          | Description                        |
|-----------------------------------------------------|------------------------------------|
| [`Notifications`](../../../notifications/README.md) | The caller's notifications         |
| `*zap.Logger`                                       | Structured logging                 |
| [`rest.Server`](../../README.md)                    | HTTP server for route registration |
