# workspacepurge

Purge of the deleted workspaces.

## Overview

A workspace deleted by an instance admin ([workspaces](../workspaces/README.md#deletion)) is hidden at once and kept, and can be restored, for the instance's purge delay: the `workspaces.purge_days` instance setting (category `workspaces`, 1 to 3650 days, 30 by default). Once it passed, this module deletes the workspace for good.

Every hour, on one server at a time (the `workspaces.purge` lock of `db.RunExclusive`), `PurgeOnce` lists up to 10 workspaces deleted before the cutoff (`Workspaces.PurgeBefore`), oldest first, and purges each one:

1. Its files, through [files](../files/README.md) (`DeleteWorkspaceFiles`): each file goes with its renditions and the bytes behind them, and the storage counter gets back what they held. The foreign key alone would drop the rows but leave the bytes and the counter behind.
2. Its row (`PurgeWorkspace`), which takes everything else with it: every foreign key to `workspaces` cascades (members' workspace names and memberships, projects and tasks, documents, chats and calls, calendars, labels, notifications, settings, connected apps' grants...). Document blocks that only the workspace's versions held go with the documents' orphan-blocks sweep.

Each workspace is purged on its own, outside the transaction that holds the lock, so one failing is logged and left to the next run without holding back or undoing the others. The row is only deleted if the workspace is still deleted before the cutoff: one restored, or restored and deleted again, since it was listed stays. A restore is refused once a workspace is due (`ErrRestoreTooLate`), so the purge never deletes the files of a workspace in use.

What a purge leaves: the members' accounts (users are instance-wide, whether they belong to other workspaces or not), the admin log entries about the workspace, and the sessions that named it (they keep working for the user's other workspaces).

Lowering the purge delay purges at the next run the workspaces deleted longer ago than the new value.

## Handler

| Method      | Description                                                                                      |
|-------------|--------------------------------------------------------------------------------------------------|
| `PurgeOnce` | Runs one purge at a given time and returns how many workspaces it purged; exported for the tests |

## Dependencies

| Dependency                              | Description                                           |
|-----------------------------------------|-------------------------------------------------------|
| [`Files`](../files/README.md)           | Deletes a workspace's files with their bytes          |
| [`Workspaces`](../workspaces/README.md) | The cutoff of the purge, from the purge delay setting |
| [`db.Handler`](../db/README.md)         | The purge lock, the workspaces due and their deletion |
| `*zap.Logger`                           | Structured logging                                    |

## fx integration

```go
fx.New(
    workspacepurge.Module,
    // ...
)
```

The module starts the hourly purge with the application and stops it with it.
