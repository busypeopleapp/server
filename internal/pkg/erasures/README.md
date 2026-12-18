# erasures

Erasure of a member's data from a workspace (GDPR erasure).

## Overview

A member erases their own data from a workspace, or an instance admin erases it on the member's written request (the SaaS can relay one). Their account stays: it may belong to other workspaces, and deleting an account is another matter. The routes are in the [workspaces resource](../rest/resources/workspaces/README.md#erasure).

### Request

`Request` runs in one transaction:

1. Checks the member (`SelectErasureCheck`, which locks the workspace row so two admins erased together cannot leave it without one): `ErrNotMember` for someone with no membership, `ErrLastAdmin` for the last active admin of a workspace that has other members (they name another admin first). A workspace's only member can erase themself: the workspace stays, empty of them.
2. Records the erasure in `workspaces_erasures` (workspace, user, requested by, requested at). Requesting an erasure already waiting does nothing more.
3. Closes the membership with [workspaces](../workspaces/README.md) `RemoveMember`, whose `WorkspaceRemovedMember` event makes realtime, chats and the rest react as for any removal: the member is gone from every list and socket of the workspace at once.
4. Clears `workspaces.owner` when they were the workspace's SaaS owner.
5. Writes an instance admin's request to the admin log (`delete` of `workspace_members`, the member's id only).

### Erasure

Every minute, on one server at a time (the `workspaces.erasures` lock of `db.RunExclusive`), `EraseOnce` takes up to 10 erasures, oldest first, and runs each on its own (`Erase`): one failing is logged and left to the next run.

1. The files that go with the member (`SelectErasureFiles`): those of their messages, call backgrounds and profile picture, those of their comments' bodies, and their unfinished uploads, through [files](../files/README.md) (`Delete`), with their renditions, their bytes and the storage counter.
2. In one transaction, every other row, by the `Erase*` and `Anonymize*` queries of `repository/erasures.sql` (below), then the erasure row, and the `WorkspaceMemberErased` message.

Every step is idempotent, so an erasure cut short runs again from the start. Rows are scoped to the workspace: the member's data in other workspaces stays.

| What                   | Becomes                                                                                                                                                                                                                                                                                    |
|------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Membership             | Deleted: membership (position, picture), workspace names, onboarding, project, project group and group memberships, favorite projects, working-hours exemption                                                                                                                             |
| Personal state         | Deleted: notifications they received and those about what they did, email preferences, sessions naming the workspace, mails queued to them, OAuth grants and calls, key-backup chunks of the workspace                                                                                     |
| Chat messages          | Tombstones: body, payload, ciphertext, mentions and author cleared, marked deleted, so threads keep their shape. Their earlier versions, files, reactions, polls and pins go, and the chat log entries that copy them                                                                      |
| Chat participation     | Deleted: chat memberships, bans of them, thread follows, call attendance, call backgrounds, poll votes, reactions, the MLS welcomes of their devices                                                                                                                                       |
| Comments               | Tombstones: author cut, marked deleted, body emptied (its versions go; its blocks with the documents' orphan-blocks sweep). Reactions to them and theirs go. A task thread left with no comment goes, as when its last is deleted                                                          |
| Pages                  | Deleted: restricted pages only they could open (owned by them alone, shared with no one). Their ownerships, access grants, favorites, recents, follows, reviewer roles, approvals and reminders go too                                                                                     |
| Calendars              | Deleted: their personal calendar with its events, preferences, attendance answers, feeds, CalDAV passwords, sync states                                                                                                                                                                    |
| Guest invitations      | Revoked, kept without their sender                                                                                                                                                                                                                                                         |
| Projects               | Deleted: their personal boards                                                                                                                                                                                                                                                             |
| Shared work            | Kept, without them (null): tasks (unassigned), pages and blocks, folders, links, steps, properties, threads, shared events, shared boards, groups, chats, calls, pins, polls, project activity, settings, files in shared pages, the custom emoji they added or deleted (and their images) |
| User ids without a key | Removed: message mentions, board assignees, chat log recipients                                                                                                                                                                                                                            |

Left as they are: the account and everything account-wide (devices, identities, other workspaces), the admin log (ids only), the `direct_key` of their direct chats (the chat stays for the other person), and the task snapshots of topic chats (`subject_sync`, refreshed at the next sync).

A member added again before their erasure ran loses that membership with it: an erasure takes a minute at most.

## Handler

| Method      | Description                                                                     |
|-------------|---------------------------------------------------------------------------------|
| `Request`   | Records an erasure and closes the membership at once                            |
| `EraseOnce` | Runs the erasures waiting, returns how many it finished; exported for the tests |
| `Erase`     | Erases one member's data from one workspace                                     |

| Error          | When                                                                  |
|----------------|-----------------------------------------------------------------------|
| `ErrLastAdmin` | The member is the last active admin of a workspace with other members |
| `ErrNotMember` | The user has no membership in the workspace, nor an erasure waiting   |

## Realtime

`WorkspaceMemberErased` (chat channel, routed by workspace) becomes a `workspace.member_erased` frame on the workspace's sockets ([realtime](../realtime/README.md)), `{"user": "<id>"}`: clients drop that member's messages and comments from their caches and show their work as a former member's. One frame, not one per row.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_erasures_<category>_...`).

| Metric                     | Type    | Labels | Description                                                                        |
|----------------------------|---------|--------|------------------------------------------------------------------------------------|
| `erasures_requested_total` | counter |        | Erasures of a member's data requested (a request for one already waiting included) |
| `erasures_erased_total`    | counter |        | Erasures of a member's data done                                                   |
| `erasures_failed_total`    | counter |        | Erasure runs that failed for one member, left to the next run                      |

## Dependencies

| Dependency                              | Description                                                  |
|-----------------------------------------|--------------------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)   | Records the erasures instance admins request                 |
| [`Broker`](../broker/README.md)         | Publishes `WorkspaceMemberErased`                            |
| [`Files`](../files/README.md)           | Deletes the member's files with their bytes                  |
| [`Workspaces`](../workspaces/README.md) | Reads the workspace, closes the membership, clears the owner |
| [`db.Handler`](../db/README.md)         | The job's lock, the erasure rows and queries                 |
| `*zap.Logger`                           | Structured logging                                           |

## fx integration

```go
fx.New(
    erasures.Module,
    // ...
)
```

The module starts the job, every minute, with the application and stops it with it. It is a server module (`serverModules` of [cmd/server](../../../cmd/server/README.md#modules)).
