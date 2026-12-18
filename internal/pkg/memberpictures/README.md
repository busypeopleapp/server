# memberpictures

Profile pictures of workspace members: one per member and workspace, like their workspace names and position. This package runs a change from end to end: it stores the image with [files](../files/README.md#profile-pictures), makes it the member's with [workspaces](../workspaces/README.md#member-pictures), deletes the picture it replaces, and notifies a member whose picture a workspace admin changed. Served over REST by the [workspaces resource](../rest/resources/workspaces/README.md#member-pictures).

## Handler

| Method   | Description                                                                                                                                                                                       |
|----------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Set`    | Stores an image as a member's picture, in place of the one they had, which is deleted; returns the picture (`File`, `Color`). The actor is the member or a workspace admin (the caller checks it) |
| `Remove` | Removes a member's picture and deletes it, even while the workspace does not use pictures. Nothing happens without one                                                                            |

`Set` refuses before storing anything when the workspace does not use pictures (`workspaces.ErrPicturesDisabled`, its `workspace.member_pictures` setting) or the member is not an active one (`workspaces.ErrNotMember`); a refused image is a `*files.PictureError`, and storing it can fail with `files.ErrQuota` or `files.ErrNoStorage`. The stored picture is deleted when making it the member's fails. The replaced picture is deleted once the change is committed; a failure to delete it is only logged.

## Notifications

When the actor is not the member, the member is notified in the transaction of the change, the actor as its actor, with no data:

| Kind                     | When                                  | Email line                             |
|--------------------------|---------------------------------------|----------------------------------------|
| `member.picture_set`     | An admin set the member's picture     | "{actor} changed your profile picture" |
| `member.picture_removed` | An admin removed the member's picture | "{actor} removed your profile picture" |

The package registers their describer with [notifications](../notifications/README.md). Pictures never appear in emails.

## Dependencies

| Dependency                                    | Description                                                                 |
|-----------------------------------------------|-----------------------------------------------------------------------------|
| [`Files`](../files/README.md)                 | `CreateProfilePicture`, `DeleteFiles`                                       |
| [`Workspaces`](../workspaces/README.md)       | `MemberPicturesUsed`, `IsMember`, `SetMemberPicture`, `RemoveMemberPicture` |
| [`Notifications`](../notifications/README.md) | `Notify`, `RegisterDescriber`                                               |
| [`db.Handler`](../db/README.md)               | The transaction of a change                                                 |
| `*zap.Logger`                                 | Structured logger                                                           |

## fx integration

`Module` provides `*Instance` from `*files.Instance`, `*workspaces.Instance` and `*notifications.Instance`, and registers the describers (`fx.Invoke`).
