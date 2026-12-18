# projectevents

Publishes the live events of projects: every change of a project, its members, boards, statuses, milestones, labels, sprints or tasks, so open clients refresh what they show. [projects](../projects/README.md) calls it in the transaction of each change; [realtime](../realtime/README.md) delivers the events to sockets as `project.event` frames.

## Publishing

`Publish(ctx, tx, Event)` writes a [`ProjectEvent`](../broker/messages/project_event.go) to the outbox on `ChannelProjects`, routed by workspace, in the caller's transaction. It goes out once that commits (the outbox wakes on commit, see [broker](../broker/README.md#wake-up-on-commit)).

| `Event` field | Description                                                                          |
|---------------|--------------------------------------------------------------------------------------|
| `Project`     | The project that changed                                                             |
| `Type`        | Kind of change, e.g. `task.updated` (constants in [projects](../projects/events.go)) |
| `Data`        | What changed, as identifiers (JSON); clients read the objects back through REST      |
| `Only`        | Restricts the event to these users (an unshared board's owner)                       |
| `Also`        | Adds users outside a private project's audience (a member just removed)              |

## Recipients

The project's workspace and privacy are read in the transaction, so a change of privacy or members applies to its own event.

| Project | Recipients                                                 |
|---------|------------------------------------------------------------|
| public  | every socket of the workspace (no recipient list)          |
| private | its members and the workspace's active admins, plus `Also` |
| any     | only `Only`, when given                                    |

A private project without anyone to tell publishes nothing.

## Group events

`PublishGroup(ctx, tx, GroupEvent)` does the same for a project group (`Group`, `Type`, `Data`): it writes a [`ProjectGroupEvent`](../broker/messages/project_group.go) on `ChannelProjects`, routed by workspace, which [realtime](../realtime/README.md#project-group-events) sends as `project_group.event` frames. The group's workspace and privacy are read in the transaction: an open group's events go to every socket of the workspace, a private one's to its members and the workspace's active admins. A private group without anyone to tell publishes nothing.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_projectevents_events_...`).

| Metric            | Type    | Labels | Description                                                                                                                                                              |
|-------------------|---------|--------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `published_total` | counter | `type` | Live events published, by event type (`project.created`, `task.updated`, `board.deleted`...); counted when written to the caller's transaction, so a rollback still counts |

## Dependencies

| Dependency                      | Description                     |
|---------------------------------|---------------------------------|
| [`Broker`](../broker/README.md) | Publishing on `ChannelProjects` |
| [`db.Handler`](../db/README.md) | Project scope and audience      |

## fx integration

```go
fx.New(
    projectevents.Module,
    // ...
)
```

Loaded with `projects`, which depends on it.
