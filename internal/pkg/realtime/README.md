# realtime

Keeps the clients' WebSocket connections on this server instance and delivers live events to them: chat events (phase 1), project events, presence. [Integrations](../integrations/README.md) open the same socket to receive their events (see [Integration sockets](#integration-sockets)).

## Overview

A client asks for a ticket over REST, then opens the socket with it (browsers cannot set headers on WebSocket requests). `Serve` takes over the upgraded socket:

1. loads the user's workspaces;
2. indexes the socket by user and by workspace;
3. subscribes this instance to the workspace's events on the routed broker channels (`ChannelChat`, `ChannelProjects`, `ChannelCalendars`) when it is the first local socket of that workspace;
4. marks the user online;
5. starts the socket's read and write loops.

A frame that cannot be delivered is lost: when the socket opens again, the client [catches up](#catch-up) on the changes it missed. Messages are always sent through REST, never through the socket.

<details>
<summary>Text version of the flow</summary>

```
POST /realtime/tickets ──► CreateTicket ──► Redis (30 s, single use)
GET /realtime?ticket= ──► ConsumeTicket ──► upgrade ──► Serve
                                                          │
              broker.Subscribe(ChannelChat|ChannelProjects|ChannelCalendars, workspace)  (first local socket)
                                                          │
broker (routed by workspace) ──► handler ──► SendToWorkspace / SendToUsers ──► sockets
```

</details>

## Subscriptions

Each workspace counts its local sockets. When the count drops to zero, the instance unsubscribes after `UnsubscribeGrace` (60 s), unless a socket of that workspace connects in the meantime; a reconnect therefore does not churn broker bindings.

A workspace is counted only once subscribed to, on every channel: when the broker refuses one, the channels already subscribed are released and the socket is not served. That socket then releases only the workspaces it holds, never those of the others.

## Sockets

| Constant             | Value | Role                                                               |
|----------------------|-------|--------------------------------------------------------------------|
| `PingPeriod`         | 25 s  | Server pings; each pong keeps the user online                      |
| `PongWait`           | 60 s  | A socket silent for longer is closed                               |
| `WriteWait`          | 10 s  | Time allowed to write a frame                                      |
| `SessionCheckPeriod` | 1 min | The socket's session is checked; an ended or expired one closes it |
| `MaxFrameSize`       | 4 KiB | Largest client frame                                               |
| `SendBuffer`         | 256   | Frames queued for a client before it is closed as too slow         |

Frames are JSON `{type, workspace, chat, seq, data}`.

| Direction        | Types                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
|------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Server to client | `chat.event`, `project.event`, `project_group.event`, `projects.access.changed`, `projects.favorites.changed`, `calendar.event`, `document.event`, `document.steps`, `document.awareness`, `document.editors`, `notification`, `user.updated`, `e2ee.updated`, `sessions.changed`, `workspace.member.updated`, `workspace.integration.updated`, `workspace.integration.deleted`, `workspace.state`, `workspace.member_erased`, `workspace.emoji`, `presence`, `typing`, `call.signal` (reserved), `pong`, `error`; to an integration's socket only `integration.event`, `integration.gap`, `integration.ready`, `pong`, `error` |
| Client to server | `ping`, `presence.heartbeat`, `presence.idle`, `presence.active`, `chat.watch`, `chat.unwatch`, and the types other packages handle (`typing`, `document.join`, `document.awareness`, `document.leave`); anything else gets an `error` frame (`unknown_type`)                                                                                                                                                                                                                                                                                                                                                                   |

Close codes beyond the standard ones: `4401` session ended, its close text the reason (`signed_out`, `ended_elsewhere`, `password_changed`, `password_reset`, `ended_by_admin`, `account_deactivated` or `expired`), `4403` removed from a workspace, or the workspace was deleted. `1008` closes a client too slow to read its frames, `1001` a server that stops. An integration's socket has its own frames and close codes: see [Integration sockets](#integration-sockets).

## Watching chats

A socket follows a chat it is not a member of with `{type: "chat.watch", workspace, chat}`, and stops with `chat.unwatch`: public channel previews. The workspace must be one of the socket's (`invalid_workspace`), and the watch checker that chats sets (`SetWatchChecker`) must allow it: the readers of the chat's messages, so a public channel the user is not banned from (`not_allowed` otherwise, and always without a checker). A socket watches up to `MaxWatchedChats` (5) chats; one more drops the oldest. Closing the socket drops them all.

Chats sends a watched chat's events to its watchers (`Watchers`, `SendToWatchers`) as `chat.event` frames, like its members get them, and stops watches (`Unwatch`) when the watcher joins or may no longer read the chat; see [chats](../chats/README.md#live-events-for-readers). Watches are local to the socket's instance: nothing is stored or relayed.

## Presence

| Redis key (under the cache prefix) | Content                                                                 |
|------------------------------------|-------------------------------------------------------------------------|
| `realtime:presence:online`         | Sorted set of online users, scored by last activity                     |
| `realtime:presence:status:<user>`  | Status the user chose (`away`, `dnd`); absent means online              |
| `realtime:presence:last_seen`      | Hash of last activity of users gone offline                             |
| `realtime:presence:active`         | Sorted set of users with a socket not idle, scored by its last activity |

A socket, a pong or a heartbeat adds the user to the online set; a user added there (not just refreshed) is published online. `Sweep`, run every `SweepPeriod` (20 s) on each instance, removes users without activity for `PresenceTTL` (60 s) and publishes them offline; the removal is atomic, so concurrent sweeps publish each change once. `SetStatus` stores the chosen status and publishes it.

**Away on their own.** A client may tell the server its user is idle there (no input for a while, the screen locked, the app in the background) with a `presence.idle` frame, and back with `presence.active`. A socket is active until it says otherwise, so clients that never send them keep their users online as before. The pongs and heartbeats of a socket that isn't idle also refresh the user in the active set. A user online without a chosen status, missing from the active set or not refreshed there for `PresenceTTL`, reads as `away` with `auto` set: every socket of theirs is idle. `Sweep` also removes users from the active set after `PresenceTTL` and publishes those still online, without a chosen status, away (so within about 80 s of their last socket going idle); a socket that says `presence.active`, or a new one, puts the user back and publishes them online. A status chosen by the user always wins. Being away this way also lets the batched chat and notification emails go out, as they do for a user away by choice.

Each change is published as `PresenceChanged` on `ChannelChat`, once per workspace of the user, and flushed right away. Every instance with sockets for the workspace forwards it as a `presence` frame (`data`: `user`, `status`, `last_seen` when offline, `auto` when away on their own); outside tools can bind to the same exchange.

## Project events

A [`ProjectEvent`](../projectevents/README.md) on `ChannelProjects` is forwarded by every instance with sockets for its workspace as a `project.event` frame, `data` being `{type, project, data}`: to its recipients' sockets, or to every socket of the workspace for a public project. Clients read the changed objects back through REST.

## Project group events

A [`ProjectGroupEvent`](../projectevents/README.md#group-events) on `ChannelProjects` is forwarded the same way as a `project_group.event` frame, `data` being `{type, group, data}`: to its recipients' sockets, or to every socket of the workspace for an open group.

A [`ProjectsAccessChanged`](../projects/README.md#inheritance) on `ChannelProjects` (a user added to or removed from a project group, a group deleted, a project moved to another group) is forwarded by every instance with sockets for its workspace as a `projects.access.changed` frame to the user's own sockets, `data` being `{gained, lost}`, the ids of the projects the user gained and lost (both always lists): a client refreshes its projects list, and leaves a project it lost.

A [`ProjectsFavoritesChanged`](../projects/README.md#favorites) on `ChannelProjects` (a user added a project to their favorites or removed it) is forwarded the same way as a `projects.favorites.changed` frame to the user's own sockets, `data` being `{project, favorite}`: the project's id, and whether it is a favorite now.

## Document events

A [`DocumentEvent`](../documents/README.md#live-events) on `ChannelDocuments` is forwarded by every instance with sockets for its workspace as a `document.event` frame to every socket of the workspace, `data` being `{type, data}`. It carries identifiers only, so it goes to everyone: clients read the change back through REST, which shows each reader what they may see. An event naming `users` (a change of their own, as `reminders.changed`) goes only to their sockets.

## Notifications

A [`NotificationCreated`](../notifications/README.md#live-notifications) on `ChannelNotifications` is forwarded by every instance with sockets for its workspace as a `notification` frame (`{kind}`) to the sockets of the members notified only.

A [`NotificationsRead`](../notifications/README.md#live-notifications) is forwarded the same way, as a `notifications.read` frame, to the sockets of the member who marked notifications read only, the one that did included: `{ids}`, or `{all: true}` for all those of the workspace. Clients update their list, and read the unread count back through REST.

## Forms

When a [form](../chats/README.md#forms) of a bot changes, the chats [relay](#relay) a `form.updated` frame to the sockets of the person who opened it: `{id, state, submission}`. The app reads the form again (`GET /forms/{id}`); `expired` tells it was deleted. A frame missed is not sent again: read the form once connected again.

## Calendar events

A [`CalendarEvent`](../calendars/README.md#live-events) on `ChannelCalendars` is forwarded by every instance with sockets for its workspace as a `calendar.event` frame to every socket of the workspace, `data` being `{type, calendar, data}`. It carries identifiers only, so it goes to everyone: clients read the change back through REST, which shows each reader what they may see of the calendar.

## User updates

A [`UserUpdated`](../users/README.md) (normal channel, handled once) is relayed to the user's own sockets on every instance as a `user.updated` frame, so their other tabs follow: `data` is `{user, time_zone, locale}`, their preferences after the change (`time_zone` `null` when unset), sent whatever changed: a new language alone sends it too. A socket is indexed under each of its user's workspaces, so the frame goes through one of them ([relay](#relay-and-client-frames)), once per socket. Like every relayed frame, a missed one is lost: clients read the user back through REST on reconnect.

An [`E2EEIdentityUpdated`](../e2ee/README.md) (normal channel, handled once) is relayed the same way to the user's own sockets as an `e2ee.updated` frame, so their other devices and tabs follow a change of their end-to-end encryption identity: a device added (a linked one too) or revoked, a new identity, an account restored from its key backup, a key backup set up or removed. `data` is `{version}`, the identity's version after the change; clients read the identity, devices and backup back through REST, and on reconnect.

## Session changes

A `SessionStarted` or a `SessionRenamed` (normal channel, handled once) is relayed to the user's own sockets as a `sessions.changed` frame, `data` empty: their sessions list (Settings > Security) reads `GET /users/me/sessions` again.

A [`SessionsEnded`](../auth/README.md) (normal channel, handled once) closes the ended sessions' sockets on every instance with `4401` and the reason as close text (`EndSessions`, through the [relay](#relay-and-client-frames)), then sends `sessions.changed` to the user's other sockets. A socket whose session ends unnoticed (expired) is closed at its next session check (`SessionCheckPeriod`) with the `expired` reason.

## Member updates

A `WorkspaceMemberUpdated` on `ChannelChat` (routed by workspace) is sent to the local sockets of the workspace as a `workspace.member.updated` frame: `data` is `{user, title, first_name, middle_name, last_name, nickname, position, picture, bot}`, the member's workspace names, position and profile picture after the change (`position` `null` without one; `picture` `{id, color}`, `null` without one or when the workspace does not use them). For an integration's bot, `bot` is `true`: its integration may have changed (name, handle, logo, scopes), which these fields do not carry, so clients read the member again (`GET /workspaces/members/{user_id}`) for its `bot` block. Every change of an integration sends one, while its bot is a member.

## Workspace state

A `WorkspaceStateChanged` on `ChannelChat` (routed by workspace) is sent to the local sockets of the workspace as a `workspace.state` frame: `data` is `{state}`, the [state](../workspaces/README.md#states) an instance admin just set (`active`, `read_only` or `locked`), so clients switch at once. Sockets stay open in every state.

An [`IntegrationChanged`](../integrations/README.md#events-to-the-web-app) on `ChannelChat` (routed by workspace) is sent to the local sockets of the workspace's admins it names as a `workspace.integration.updated` frame, or `workspace.integration.deleted` when it was removed: `data` is `{id}`, the integration's id; clients read it back through REST. The integration's own sockets on the instance check it at once ([Integration sockets](#integration-sockets)).

A `WorkspaceMemberErased` on `ChannelChat` (routed by workspace) is sent to the local sockets of the workspace as a `workspace.member_erased` frame: `data` is `{user}`, a former member whose data was just [erased](../erasures/README.md), so clients drop their messages and comments from their caches (they are tombstones now) and show their work as a former member's.

## Custom emoji

A `WorkspaceEmojiChanged` on `ChannelChat` (routed by workspace) is sent to the local sockets of the workspace as a `workspace.emoji` frame, once a [custom emoji](../customemoji/README.md) was added or deleted: `data` is `{action, shortcode}`, `action` being `added` or `deleted`, with `file`, `created_by` and `created_at` for an added one, so clients update their list without reading it back.

## Membership changes

A `WorkspaceRemovedMember` (normal channel, handled once) is fanned out as `RealtimeDisconnect` on `ChannelChat`, routed by the workspace; every instance with sockets for it closes the user's sockets with `4403`, and clients reconnect with a fresh list of workspaces. A `WorkspaceDeleted` is fanned out the same way, as a `RealtimeDisconnect` with `WholeWorkspace` set: every socket of the workspace closes with `4403` (`DisconnectWorkspace`), and its members reconnect without it.

## Stored changes

The [`changes`](changes) package stores the live changes in `realtime_changes`, so that a client that was away can [catch up](#catch-up) on them.

- **What.** Every frame above that tells of a change, `ChangeFromEnvelope` being the one place that reads it from its broker message, for the sockets and the storage alike: project and project group events, project access and favorites, calendar and document events, notifications, members, workspace state, custom emoji, integrations, and the user's own changes (preferences, encryption identity, sessions). Not stored: presence, typing, awareness and document steps, which are read again, and `chat.event`: chats keep [their own log](../chats/README.md).
- **When.** The broker calls the [recorder](../broker/README.md#recording) as it saves the message to the outbox, in the transaction of the change: a change rolled back stores nothing, and a package that publishes such a message has nothing to do.
- **For whom.** One row per audience: the workspace (its id) for a change told to everyone, or each user told. A user's own changes have no `workspace`.
- **Id.** A row has the id of the broker message, which the live frame carries as `id`: the client's cursor. Ids are given before the commit, so a slow transaction may add a row with an id older than one already sent.

**Compaction.** Every minute, one server instance at a time deletes the changes that a later one repeats for the same audience (same type, workspace and data, compared by `content_hash`): a task updated 200 times ends up as one row. Changes saying different things are all kept, in order: a page moved from A to B, then from B to C, names different folders to reload. The transactions of the changes only insert, so they never wait for each other.

**Retention.** The same job deletes the changes older than the retention, 10000 at a time:

| Setting                           | Type     | Default | Description                                                                      |
|-----------------------------------|----------|---------|----------------------------------------------------------------------------------|
| `realtime.changes.retention_days` | `uint16` | `3`     | Days a change is kept, from 1 to 30; a client away for longer reloads everything |

**Personal data.** Frames carry identifiers, except `workspace.member.updated`, which carries the member's names: erasing a member deletes theirs, in the same transaction.

## Catch-up

A client keeps a cursor, `last_event_id`: the `id` of the last frame it handled, or the one of the last `realtime.ready` frame if later. It opens its next socket with it (`GET /realtime?ticket=...&last_event_id=...`), and `Serve` sends, in this order:

1. `realtime.gap`, `{last_event_id}`, only when changes may be missing: the client reloads what it shows. Nothing is replayed then;
2. the changes stored since the cursor, as the frames they were sent as, in id order;
3. `realtime.ready`, `{last_event_id, replayed}`: the new cursor, and how many changes were replayed. It is always sent, first when the client gave no cursor;
4. the live frames, starting with those that came during the catch-up. They wait for it to end (`MaxHeldFrames`, 2000, past which the socket is closed as too slow), so an older change never comes after a newer one.

A client must not keep the id of a frame it got before `realtime.ready`, and must bear a change coming twice.

- **Which changes.** The user's own, and those of the workspaces they are a member of now: nothing of a workspace they left, their own notifications there included.
- **Repeats.** The changes of the minute before the cursor are sent again, since a slow transaction may have stored one with an older id. A transaction open for more than a minute after it published may still be missed.
- **Gap.** The cursor is older than the retention, is from the future (not given by this server), or more than `MaxReplayedChanges` (2000) changes came since. After the retention is raised, cursors older than the previous one miss what was already deleted, without a gap.
- **Failure.** When the changes can't be read, the socket closes with `1011`, without `realtime.ready`: the client tries again with the same cursor.
- **Chats.** Their events are not replayed: after `realtime.ready`, the client calls `GET /chats/sync`, then `GET /chats/{id}/events` for the chats that moved.

`realtime` declares the reader (`ChangesReader`), which `changes` sets with `SetChangesReader`. `GET /realtime/events` gives the same changes, a page at a time, to an app that wakes up without a socket: see the [resource](../rest/resources/realtime/README.md#get-realtimeevents).

## Integration sockets

A member's ticket is stored as `<user>:<session>`, followed by `:native` when its session is a non-browser client's (the desktop, mobile or command line app); the REST resource skips the socket's Origin check for those. A browser's keeps the format from before the flag, so every server of a rolling deploy reads it, and a ticket without the flag reads as a browser's.

An [integration](../integrations/README.md) gets a ticket with its access token (`CreateIntegrationTicket`; the ticket remembers the integration, its workspace, its bot and the generation of its secret), then opens the socket with it, optionally catching up: `GET /realtime?ticket=...&last_event_id=<event id>`. `ServeIntegration` takes the socket over. It is a different socket from a member's: it is indexed by its integration only, so no member frame (presence, typing, chat, project, document events...) ever reaches it, and it carries the integration's [events](../integrations/README.md#events) only.

| Frame               | `data`                                                                                                                                                       |
|---------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `integration.event` | The event, the same JSON object as its webhook body (`{id, type, time, integration, workspace, actor, object, changes}`); `workspace` is set on every frame  |
| `integration.gap`   | `{last_event_id}`: the id it gave is no longer stored (older than the 7 days of retention) or unknown, so events may be missing: read the state through REST |
| `integration.ready` | `{last_event_id, replayed}`: the catch-up is over, live events follow; `last_event_id` is the last event sent (`null` before the first), `replayed` how many |
| `pong`              | Answers a `ping`                                                                                                                                             |
| `error`             | `{code}`: `unknown_type` for any client frame but `ping`, `invalid_frame` for one that is not JSON                                                           |

On connect, the socket's pump:

1. with `last_event_id` still stored for the integration: sends every event after it, in id order, then `integration.ready`;
2. with `last_event_id` no longer stored: sends `integration.gap`, then `integration.ready`, and goes on with the events stored after that moment;
3. without `last_event_id`: sends `integration.ready`, and goes on with the events stored after that moment.

Live events: the [integrations](../integrations/README.md#events) store each event with an `IntegrationEventStored` broker message (`ChannelChat`, routed by workspace, published in the transaction that stores the event) carrying ids only. Each instance with sockets of the integration wakes them, and each socket reads the events stored after the last one it sent, from the primary, a page of `IntegrationEventsPage` (100) at a time. An integration's events commit in the order of their ids, so reading after the last one sent never skips one; the broker message only wakes the pump, so a catch-up and live events never repeat nor skip an event. The integration's socket counts towards the instance's subscriptions of its workspace, like a member's.

An integration's events are never dropped for a slow socket: the pump waits for room in its queue, and a socket that does not read is closed by its write deadline (`1001`). The client may only send `ping` (anything else gets an `error` frame, the socket stays open); WebSocket pings keep it counted.

| Close code | When                                                                                                                                              |
|------------|---------------------------------------------------------------------------------------------------------------------------------------------------|
| `4401`     | The integration was removed or its secret changed (it must run its setup again): its events stored before are sent first (`installation.deleted`) |
| `4403`     | Integrations are off for its workspace (instance, plan or workspace switch), or the workspace was deleted                                         |
| `4429`     | More than `MaxIntegrationSockets` (5) sockets of the integration are open, across instances: the new one is closed at once                        |
| `1011`     | The catch-up could not be read                                                                                                                    |

Every minute (`SessionCheckPeriod`), and at once on an `IntegrationChanged` about it, a socket checks its integration through the checker the integrations set (`SetIntegrationChecker`, answering `ErrIntegrationRevoked` or `ErrIntegrationsOff`; without a checker, the socket closes at its first check), then sends the events stored since its last one, in case a broker message was missed. A failed check keeps it open. The integration's access token may expire while the socket is open: the socket depends on the integration, not on the token.

The open sockets of an integration are counted in Redis (`realtime:integration:<id>:sockets`, a sorted set scored by the last pong): a socket its server lost stops counting after `IntegrationSlotTTL` (85 s). Two sockets opening at once past the limit may both be refused, never both let in.

## Handler

| Method                    | Description                                                                                                    |
|---------------------------|----------------------------------------------------------------------------------------------------------------|
| `CreateTicket`            | Single-use ticket for a user's session, valid `TicketTTL` (30 s), flagged `Native` for a non-browser client's  |
| `CreateIntegrationTicket` | Single-use ticket for an integration, valid `TicketTTL` (30 s)                                                 |
| `ConsumeTicket`           | Validates and deletes a ticket, returning its user, session and `Native` flag, or its integration              |
| `Serve`                   | Takes over an upgraded socket                                                                                  |
| `ServeIntegration`        | Takes over an upgraded socket of an integration ([Integration sockets](#integration-sockets))                  |
| `SetIntegrationChecker`   | Sets what tells whether an integration's socket may stay open                                                  |
| `SendToWorkspace`         | Sends a frame to the local sockets of a workspace's members                                                    |
| `SendToUsers`             | Sends a frame to the local sockets of some users of a workspace                                                |
| `EndSessions`             | Closes the sockets of some sessions of a user on every instance, with `4401` and the reason                    |
| `DisconnectUser`          | Closes the local sockets of a user                                                                             |
| `DisconnectWorkspace`     | Closes the local sockets of a workspace's members and integrations (it was deleted)                            |
| `SetWatchChecker`         | Sets who may watch a chat (`chat.watch`)                                                                       |
| `Watchers`                | Users with a local socket watching a chat                                                                      |
| `SendToWatchers`          | Sends a frame to the local sockets of some users watching a chat                                               |
| `JoinRoom`                | Puts a user in a room for `RoomTTL`                                                                            |
| `LeaveRoom`               | Takes a user out of a room                                                                                     |
| `RoomMembers`             | Users in a room                                                                                                |
| `Unwatch`                 | Stops some users (or all) watching a chat                                                                      |
| `SetStatus`               | Sets the status a user chose and publishes it                                                                  |
| `GetPresence`             | Presence of some users                                                                                         |
| `Sweep`                   | One offline sweep (the ticker runs it; exported for tests)                                                     |
| `Enabled`                 | Whether realtime runs (false without the cache store); exposed as `realtime_enabled` by `GET /settings/public` |
| `Start` / `Stop`          | Register the broker handlers and start the sweeper / close every socket                                        |

## Relay and client frames

`Relay(ctx, workspace, users, frame)` sends a frame to users' sockets on every instance: directly to the local ones, and through Redis pub/sub (`relay:{workspace}`) to the others, which skip their own frames. Each instance subscribes to the relay channel of a workspace with its broker bindings, and keeps it through the same grace period. Nothing is stored: a missed frame is lost, so the relay only carries ephemeral frames (typing, read positions, call signals later). Without a Redis client able to subscribe, frames only reach the local sockets.

Other packages handle client frame types with `HandleClientFrames(type, handler)` (and `RemoveClientFrames`). A frame of a handled type must name a workspace of the socket (`invalid_workspace` error otherwise); the handler gets the socket's user and runs in the socket's read loop. `chats` handles `typing` this way.

## Rooms

A room is who has something open, across instances, for relaying frames to them: `JoinRoom(ctx, room, user)` adds a user (or keeps them) for `RoomTTL` (45 s), `LeaveRoom` takes them out, `RoomMembers` lists those seen within `RoomTTL` and drops the others. Rooms are sorted sets in Redis (`realtime:room:<room>`), scored by the last join. [documents](../documents/README.md#co-editing) keeps a room per open document.

## Without the cache store

Tickets, presence and the relay live in Redis. The cache store connects in its own start hook, so realtime takes its client, key prefix and relay subscription when it starts, after the store. With the cache store disabled (`REDIS_ENABLED=false`), realtime is disabled and says so in the logs: `CreateTicket`, `ConsumeTicket`, `Serve` and `SetStatus` return `ErrDisabled`; everyone reads as offline; `Relay` sends nothing; no handler, sweeper or relay runs. Chats keep working without live updates: clients catch up with the sync and events routes.

## Metrics

Declared in [metrics.go](metrics.go) and [changes/metrics.go](changes/metrics.go) (`bp_realtime_<category>_...`). Sockets and frames are those of this instance: add them up across instances.

| Metric                               | Type      | Labels    | Description                                                                                                                                                                                                                                                     |
|--------------------------------------|-----------|-----------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `sockets_open`                       | gauge     |           | Sockets open on this instance                                                                                                                                                                                                                                   |
| `sockets_opened_total`               | counter   |           | Sockets opened on this instance                                                                                                                                                                                                                                 |
| `sockets_closed_total`               | counter   | `reason`  | Sockets closed: `client` (it left), `write_failed` (a frame or ping could not be written), `session_ended`, `removed` (from a workspace), `too_slow` or `server_stop`; for integrations, `integration_revoked`, `integrations_off` or `error` (catch-up failed) |
| `sockets_catchups_total`             | counter   | `outcome` | Members' sockets opened with a last event id: `replayed` (caught up from it) or `gap` (too old, or too many changes)                                                                                                                                            |
| `integrations_sockets_open`          | gauge     |           | Integration sockets open on this instance (counted in `sockets_open` too)                                                                                                                                                                                       |
| `integrations_sockets_refused_total` | counter   |           | Integration sockets refused, past `MaxIntegrationSockets` open for their integration                                                                                                                                                                            |
| `integrations_catchups_total`        | counter   | `outcome` | Integration sockets opened with a last event id: `replayed` (caught up from it) or `gap` (no longer stored)                                                                                                                                                     |
| `integrations_events_sent_total`     | counter   | `via`     | Integration events queued to sockets: `replay` (catching up) or `live`; each is also in `frames_sent_total` (`integration.event`)                                                                                                                               |
| `changes_recorded_total`             | counter   | `type`    | Live changes stored, by frame type: one per audience (a user, or a whole workspace)                                                                                                                                                                             |
| `changes_compacted_total`            | counter   |           | Stored changes deleted because a later one says the same                                                                                                                                                                                                        |
| `changes_expired_total`              | counter   |           | Stored changes deleted past their retention                                                                                                                                                                                                                     |
| `frames_sent_total`                  | counter   | `type`    | Frames queued to sockets, by frame type: one per socket                                                                                                                                                                                                         |
| `frames_dropped_total`               | counter   |           | Frames not queued because a socket's buffer was full (that socket is closed as too slow)                                                                                                                                                                        |
| `frames_relayed_total`               | counter   |           | Frames relayed to the other instances through Redis                                                                                                                                                                                                             |
| `presence_online`                    | gaugefunc |           | Users online on every instance (heartbeat or pong in the last minute), counted in Redis once a second at most; the same on every instance, read it with `max()`                                                                                                 |

## Dependencies

| Dependency                              | Description                                                       |
|-----------------------------------------|-------------------------------------------------------------------|
| [`Broker`](../broker/README.md)         | Routed subscriptions, presence publishing, handlers               |
| [`Workspaces`](../workspaces/README.md) | A user's workspaces (sockets, user updates)                       |
| `Redis`                                 | Tickets, presence and relay publishing (the cache store's client) |
| `PubSub`                                | Relay subscriptions (from the cache store's client)               |
| [`db.Handler`](../db/README.md)         | Session checks                                                    |
| `*zap.Logger`                           | Structured logging                                                |

## fx integration

```go
fx.New(
    realtime.Module,
    // ...
)
```
