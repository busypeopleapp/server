# guests (REST resource)

The people from outside the workspace its members invited to pages and calls, for its admins (see [guests](../../../guests/README.md)). Who manages a page finds its own in the [documents resource](../documents/README.md#guests). What the guests themselves open is in the [guest resource](../guest/README.md).

## Endpoints

| Method | Path           | Auth                                                                   | Status | Description                                                                                                                                                                                                                                                                                                                                        |
|--------|----------------|------------------------------------------------------------------------|--------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| GET    | `/guests`      | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `200`  | Invitations, the last first, paginated (`Range`), `state` filters (`pending`, `accepted`, `expired`, `revoked`): `kind` (`page`, `call`) and what it opens: `document` (`id`, `name`), `chat` (`id`, `name`), the channel of the call, or `event` (`id`, `title`), the one whose calls they join. `expires_at` is null for a series without an end |
| DELETE | `/guests/{id}` | [`AuthenticatedWorkspaceAdmin`](../../middlewares/workspace/README.md) | `204`  | Revoke an invitation, whoever sent it (`404` when it is not one of the workspace's); also in a read-only workspace                                                                                                                                                                                                                                 |

Workspace admins manage every page, so each is named. An event is not always theirs to read: its `title` is null when it is private, in a private personal calendar, or deleted.

An invitation found to be lost by its sender while listing (they no longer manage the page) shows as `revoked`, even when the list is filtered on another state.

## Dependencies

| Interface | Provider                              | Use                            |
|-----------|---------------------------------------|--------------------------------|
| `Guests`  | [`guests`](../../../guests/README.md) | Invitations listed and revoked |
