# invitations

Invites people who have no password yet to a workspace: by email or, when the instance has mailing disabled, with a link to give them. Used by the routes that create accounts or invite again: the [workspaces resource](../rest/resources/workspaces/README.md) (adding a member, resending an invitation) and the [users resource](../rest/resources/users/README.md) (creating a user).

## Handler

| Method   | Description                                                                                                                         |
|----------|-------------------------------------------------------------------------------------------------------------------------------------|
| `Invite` | Mails the invitation in the caller's transaction, or returns the activation link when `Mail` is false; reuses the still valid token |

The caller reads whether mailing is enabled and passes it as `Mail`: it also records the invitation sent (`AddMemberParams.Invited`, `MarkInvited`, see [workspaces](../workspaces/README.md)), which limits how often it is sent again.

The email names who invites: their name in the workspace, with their nickname when the workspace uses them, else their email address. It tells until when it is valid in the time zone of the person invited, else the workspace's, else, when the workspace never set one, that of who invites, else UTC.

## Dependencies

| Dependency                                            | Description                          |
|-------------------------------------------------------|--------------------------------------|
| [`Auth`](../auth/README.md)                           | Activation tokens                    |
| [`Mailing`](../mailing/README.md)                     | Sends the invitation                 |
| [`Users`](../users/README.md)                         | Reads who invites                    |
| [`WorkspaceSettings`](../workspacesettings/README.md) | Whether the workspace uses nicknames |
| [`WorkHours`](../workhours/README.md)                 | Time zone "Valid until" is told in   |

## fx integration

`Module` provides `*Instance` from `*auth.I`, `*mailing.Instance`, `*users.Instance`, `*workspacesettings.Instance` and `*workhours.Instance`.
