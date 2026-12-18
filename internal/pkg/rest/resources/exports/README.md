# resources/exports

REST endpoints of the [exports](../../../exports/README.md) of members' data (GDPR access and portability): asking for one, listing the caller's, downloading an archive.

## Endpoints

| Method | Path                                    | Auth                                                                  | Status       | Description                                                      |
|--------|-----------------------------------------|-----------------------------------------------------------------------|--------------|------------------------------------------------------------------|
| POST   | `/exports`                              | [`AuthenticatedWorkspaceUser`](../../middlewares/workspace/README.md) | `201`, `200` | Export the caller's data from the session workspace              |
| POST   | `/exports/admin/{id}/members/{user_id}` | [`AuthenticatedInstanceAdmin`](../../middlewares/auth/README.md)      | `201`, `200` | Export a member's data, for an instance admin                    |
| GET    | `/exports`                              | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `200`        | The caller's exports not expired yet, latest first (100 at most) |
| GET    | `/exports/{export_id}/content`          | [`AuthenticatedUser`](../../middlewares/auth/README.md)               | `200`        | Download one of the caller's archives                            |

An export is `{id, workspace, workspace_name, user, status, requested_at, ready_at?, expires_at?, size_bytes?}`: `status` is `pending` (being built), `ready` (to download until `expires_at`, 7 days after `ready_at`) or `failed` (ask again); `workspace` turns null once the workspace is deleted, `workspace_name` stays.

`POST /exports` runs in `read_only` and `locked` workspaces too: it is what members need to leave with their data. It answers `201` with the export started, or `200` with the same requester's export of that data still pending. `429 RateLimit` when that member's data in the workspace was exported less than an hour ago (failed exports left out). The instance admins' route acts on the member's written request (written to the admin log); the archive is the admin's. `404` for an unknown workspace or someone who is not a member.

The list and the download take no workspace header: they are the requester's, account-wide, so they keep working in a locked workspace and after the member left or [erased their data](../workspaces/README.md#erasure). The download streams the ZIP (`application/zip`, `Content-Disposition: attachment; filename*=UTF-8''busypeople-<workspace slug>-<date>.zip`). Someone else's export, one not ready, or expired: `404`. `503 NoStorage` when the archive's storage is unavailable.

The archive is built in the background within minutes; its requester is then told by mail (with a link to `/exports` on the web app) and by a `workspace.export_ready` notification while a member of the workspace (`workspace.export_failed` when it failed).

## Dependencies

| Dependency                              | Description                                  |
|-----------------------------------------|----------------------------------------------|
| [`Exports`](../../../exports/README.md) | Starts, lists and opens the members' exports |
| `*zap.Logger`                           | Structured logging                           |
| [`rest.Server`](../../README.md)        | HTTP server for route registration           |
