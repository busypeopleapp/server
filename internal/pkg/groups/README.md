# groups

Groups of members that a workspace's admins manage, to grant access to documents at once (and later to mention them).

## Overview

A group belongs to a workspace and has a name, unique in the workspace whatever its case, an optional description and members. Only active members of the workspace can be added. A member removed from the workspace stays in their groups, dormant like their other memberships: listings and counts leave them out until they are added back.

## Handler

| Method         | Description                                                                                                            |
|----------------|------------------------------------------------------------------------------------------------------------------------|
| `Create`       | Create a group with its first members (at most `MaxMembersPerCall`, 500), writing an admin log entry                   |
| `Get`          | A group of a workspace, with `MembersCount` (its active members); `ErrNoSuchGroup` for a group of another workspace    |
| `List`         | Groups of a workspace by name, filtered by a partial name (`Text`) or by ids, with their total                         |
| `Update`       | Rename a group or change its description (an empty one clears it)                                                      |
| `Delete`       | Delete a group: the access it gave is no longer given                                                                  |
| `AddMembers`   | Add active members of the workspace; those already in the group are skipped, and any non-member refuses the whole call |
| `RemoveMember` | Remove a member (idempotent)                                                                                           |
| `Members`      | The group's active members, oldest first, with their total                                                             |
| `UserGroups`   | The groups of a workspace a user belongs to, to resolve their access                                                   |

Names are trimmed, 1 to 128 characters (`MaxNameLength`); descriptions at most 1,024 (`MaxDescriptionLength`). Every change is written to the admin log on subject `workspace_group`, with the users added or removed as metadata.

## Errors

| Error               | Description                                                    |
|---------------------|----------------------------------------------------------------|
| `ErrNoSuchGroup`    | The group does not exist in the workspace                      |
| `ErrInvalidName`    | Empty or too long name, or too long description                |
| `ErrUsedName`       | Another group of the workspace has the name, whatever its case |
| `ErrInvalidMembers` | Some users to add are not active members of the workspace      |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_groups_<category>_...`).

| Metric                 | Type    | Labels | Description    |
|------------------------|---------|--------|----------------|
| `groups_created_total` | counter |        | Groups created |
| `groups_deleted_total` | counter |        | Groups deleted |

## Dependencies

| Dependency                              | Description                                |
|-----------------------------------------|--------------------------------------------|
| [`Workspaces`](../workspaces/README.md) | Checks the users to add are active members |
| [`AdminLogs`](../adminlogs/README.md)   | Records every change                       |
| [`db.Handler`](../db/README.md)         | Groups and their members                   |

## fx integration

```go
fx.New(
    groups.Module,
    // ...
)
```
