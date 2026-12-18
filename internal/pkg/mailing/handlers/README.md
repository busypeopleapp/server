# mailing/handlers

Broker handlers that turn domain events into outgoing emails.

## Overview

The `handlers` package wires up broker subscriptions that listen for domain events (workspace admin granted, etc.) and queue the corresponding mail through the [`mailing.Handler`](../README.md). Each handled event lives in its own file alongside its subscription metadata; the module aggregates them and manages registration through the fx lifecycle.

Every handler is wrapped in a guard that no-ops when mailing is disabled, so events are still acked and never replayed forever just because the SMTP transport is off.

## Handled events

| Channel                                          | Message type                          | `WorkspaceID.Valid` | Mail produced                                                                                                                                                                                                                     |
|--------------------------------------------------|---------------------------------------|---------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceAddedMember`   | true                | [`mails.WorkspaceAdded`](../mails/workspace_added.go), listing the member's projects in it, unless the user has no password yet: whoever added them sends [`mails.WorkspaceInvitation`](../mails/workspace_invitation.go) instead |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeProjectAddedMember`     | n/a                 | [`mails.ProjectAdded`](../mails/project_added.go), unless the project was joined along with the workspace (`WithWorkspace`: the workspace's mail lists it)                                                                        |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceGrantAdmin`    | true                | [`mails.WorkspaceAdminGranted`](../mails/workspace_admin_granted.go)                                                                                                                                                              |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceGrantAdmin`    | false               | [`mails.InstanceAdminGranted`](../mails/instance_admin_granted.go)                                                                                                                                                                |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceRemovedMember` | true                | [`mails.WorkspaceRemoved`](../mails/workspace_removed.go)                                                                                                                                                                         |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceRevokeAdmin`   | true                | [`mails.WorkspaceAdminRevoked`](../mails/workspace_admin_revoked.go)                                                                                                                                                              |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceRevokeAdmin`   | false               | [`mails.InstanceAdminRevoked`](../mails/instance_admin_revoked.go)                                                                                                                                                                |
| [`broker.ChannelNormal`](../../broker/README.md) | `messages.TypeWorkspaceSettingsCut`   | n/a                 | [`mails.WorkspaceSettingsCut`](../mails/workspace_settings_cut.go), one per admin listed                                                                                                                                          |

The project mails (added, removed, admin granted or revoked) are not sent to someone who has not set their account (no password) yet: their invitation tells what they join.

`WorkspaceGrantAdmin` and `WorkspaceRevokeAdmin` carry a `types.NullIDV7` workspace ID. When `Valid=false` the event represents an instance-level admin grant/revoke, and the handler skips the workspace lookup, dispatching to the instance-admin mail builder instead.

## Lifecycle

`Module` registers `OnStart` / `OnStop` hooks:

- **OnStart** -- iterates the configured subscriptions and calls `broker.RegisterHandler` for each. A registration failure aborts startup with an error.
- **OnStop** -- iterates the same subscriptions and calls `broker.UnregisterHandler` so handlers are detached cleanly during shutdown.

## Adding a new event

1. Add a new file `<event_name>.go` in this package.
2. Define an unexported subscription factory `func (i *Instance) <event>Subscription() subscription` returning the channel, message type, name and a handler method.
3. Define the handler `func (i *Instance) handle<Event>(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error` that decodes the envelope, fetches what it needs through the dependencies and queues a mail via `i.mailing.NewMail`.
4. Append the new subscription to `(*Instance).subscriptions()` in `module.go`.

The skip-when-disabled wrapper is applied automatically to every registered handler.

## Dependencies

| Dependency                                         | Description                                           |
|----------------------------------------------------|-------------------------------------------------------|
| [`broker.Handler`](../../broker/README.md)         | Registers/unregisters subscriptions                   |
| `fx.Lifecycle`                                     | Start / stop hooks                                    |
| [`mailing.Handler`](../README.md)                  | Queues mails (and reports whether mailing is enabled) |
| [`users.Handler`](../../users/README.md)           | Loads the recipient user                              |
| [`workspaces.Handler`](../../workspaces/README.md) | Loads the workspace targeted by the event             |
| `*zap.Logger`                                      | Structured logging                                    |

## fx integration

```go
fx.New(
    mailing.Module,
    mailingHandlers.Module,
    // ...
)
```

The module must be wired after `mailing.Module` so the `mailing.Handler` dependency is available.
