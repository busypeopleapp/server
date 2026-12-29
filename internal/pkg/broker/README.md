# broker

Message broker with transactional outbox pattern, backed by PostgreSQL and RabbitMQ (AMQP 1.0) or [Azure Service Bus](#azure-service-bus).

## Overview

The `broker` package provides:

- Publish/subscribe messaging over RabbitMQ (AMQP 1.0) or Azure Service Bus, chosen with `BROKER_DRIVER`
- Transactional outbox pattern for reliable delivery
- Multiple typed channels with configurable priorities
- Per-message-type handler registration
- Automatic retry with fatal error detection

## Architecture

Messages flow through two paths:

![Architecture diagram](architecture.png)

<details>
<summary>Text version</summary>

```
Publish (default — outbox):
  Publish() ──► SaveToOutbox() ──► PostgreSQL outbox table
                                        │
                                   ProcessOutbox (ticker, commit, reconnection)
                                        │
                                        ▼
                                   Sender.Send() ──► RabbitMQ exchange

Publish (immediate):
  Publish(WithImmediate()) ──► Sender.Send() ──► RabbitMQ exchange

Receive:
  RabbitMQ queue ──► consumer goroutine ──► HandleMessage() ──► registered handlers (in tx)
```

</details>

## Channels

Channels are typed exchanges with a priority and exchange type.

| Channel     | Priority | Exchange Type | Description                                         |
|-------------|----------|---------------|-----------------------------------------------------|
| `High`      | 0        | Topic         | High priority messages                              |
| `Settings`  | 5        | Fanout        | Settings update broadcasts                          |
| `Normal`    | 10       | Topic         | Normal priority messages                            |
| `Projects`  | 15       | Routed        | Projects live updates (boards, tasks)               |
| `Calendars` | 15       | Routed        | Calendars live updates (calendars, events)          |
| `Documents` | 15       | Routed        | Documents live updates (the tree, access, versions) |
| `Chat`      | 20       | Routed        | Chat events and presence                            |

- **Topic** exchanges use a single shared queue (only one instance processes each message).
- **Fanout** exchanges use per-instance exclusive queues (all instances receive every message).
- **Routed** exchanges are topic exchanges with per-instance exclusive queues. Each message carries a routing key, the workspace it is about, and an instance receives only the keys it subscribed to with `Subscribe(ctx, channel, key)` (`Unsubscribe` releases it; subscriptions are counted, so callers sharing a key, like realtime and the embedded SFU, each subscribe and unsubscribe once). A new routed queue has no binding. Outside tools bind their own queue to the `busypeople/<channel>` exchange, with `#` for every workspace or one workspace id. A message no queue is bound to is dropped, which is not an error. Work that must run once per message never goes on a routed channel, since every subscribed instance would run it.

**Priority** is an outbox-level ordering mechanism (lower value = higher priority). When the outbox processor fetches the next batch, it orders by `priority, retries, created_at` — so `High` (0) messages are sent before `Settings` (5), then `Normal` (10), then `Projects`, `Calendars`, `Documents` and `Notifications` (15), then `Chat` (20). Priority does not affect RabbitMQ delivery; it only determines which pending outbox messages get picked up first within a batch.

## Message types

Defined in the `messages` sub-package via go-enum:

| Type                       | Description                                                                                                                                                                                                                                                    |
|----------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `SettingUpdated`           | A setting was updated                                                                                                                                                                                                                                          |
| `CallNodesChanged`         | A call node or a key of the calls changed; every instance tells the nodes connected to it (settings channel, see [callnodes](../callnodes/README.md))                                                                                                          |
| `GeoIPUpdated`             | A new GeoIP database was stored; every instance reloads it (settings channel, see [geoip](../geoip/README.md))                                                                                                                                                 |
| `StorageObjectCreated`     | An object was created in storage                                                                                                                                                                                                                               |
| `UserLogin`                | A user logged in                                                                                                                                                                                                                                               |
| `UserLogout`               | A user logged out                                                                                                                                                                                                                                              |
| `SessionStarted`           | A session was opened: the realtime hub sends `sessions.changed` to the user's sockets (normal channel, see [auth](../auth/README.md))                                                                                                                          |
| `SessionRenamed`           | A user named one of their sessions: the realtime hub sends `sessions.changed` to the user's sockets (normal channel, see [auth](../auth/README.md))                                                                                                            |
| `SessionsEnded`            | Sessions ended with a reason: the realtime hub closes their sockets with `4401` (normal channel, see [auth](../auth/README.md))                                                                                                                                |
| `ProjectEvent`             | A project, board or task changed (routed by workspace, see [projectevents](../projectevents/README.md))                                                                                                                                                        |
| `ProjectGroupEvent`        | A project group or its members changed (routed by workspace, see [projectevents](../projectevents/README.md#group-events))                                                                                                                                     |
| `ProjectsAccessChanged`    | A user gained or lost projects through a project group (its members changed, it was deleted, a project moved): the realtime hub sends `projects.access.changed` to the user's sockets (routed by workspace, see [projects](../projects/README.md#inheritance)) |
| `ProjectsFavoritesChanged` | A user added a project to their favorites or removed it: the realtime hub sends `projects.favorites.changed` to the user's sockets (routed by workspace, see [projects](../projects/README.md#favorites))                                                      |
| `NotificationsRead`        | A member marked notifications read: the realtime hub sends `notifications.read` to their sockets (routed by workspace, see [notifications](../notifications/README.md#live-notifications))                                                                     |
| `CalendarEvent`            | A calendar or its events changed (routed by workspace, see [calendars](../calendars/README.md#live-events))                                                                                                                                                    |
| `CallDeviceLeft`           | A device left a call's SFU room for good; chats makes it leave the call                                                                                                                                                                                        |
| `CallAudioRefused`         | A person refused a bot their audio with the SFU of their call, which cut it; chats records the answer                                                                                                                                                          |
| `CallBotChanged`           | A bot left a call, or people answered it (chat channel, routed by workspace); the SFU of the call applies it                                                                                                                                                   |
| `CallBotState`             | A bot reached the SFU of its call, or lost it; chats saves it                                                                                                                                                                                                  |
| `CallEnded`                | The call of a calendar event ended (routed by workspace); the SFU closes its room                                                                                                                                                                              |
| `CallGuestRemoved`         | A guest lost access to a call (routed by workspace); the SFU closes their connections and refuses the tokens given before                                                                                                                                      |
| `CallNodeLost`             | The SFU of a call is gone; chats ends the call                                                                                                                                                                                                                 |
| `CallQuotaReached`         | The SFU ended a call's room as the workspace ran out of its monthly call hours; chats ends the call                                                                                                                                                            |
| `PlanUpdated`              | A plan's features or limits changed, with what it allowed before and after (see [plans](../plans/README.md))                                                                                                                                                   |
| `WorkspaceAddedBot`        | The bot of an integration joined a workspace, or came back; chats opens its direct chats again (normal channel, see [chats](../chats/README.md))                                                                                                               |
| `WorkspacePlanChanged`     | Another plan, or none, was assigned to a workspace, with what was allowed before and after                                                                                                                                                                     |
| `WorkspaceSettingsCut`     | A plan change turned off or lowered workspace settings; their admins are emailed                                                                                                                                                                               |
| `IntegrationSource`        | A change of a workspace its integrations may hear about (normal channel, see [integrationevents](../integrationevents/README.md))                                                                                                                              |
| `IntegrationEventStored`   | An event stored for an integration, so the instances holding its realtime sockets send it (routed by workspace, see [realtime](../realtime/README.md#integration-sockets))                                                                                     |

Messages implement the `Message` interface (`GetType() Type`) and are JSON-serializable.

## Publishing

```go
id, err := broker.Publish(ctx, broker.ChannelNormal, messages.NewUserLogin(userID))
```

### Publish options

| Option                  | Description                                                                    |
|-------------------------|--------------------------------------------------------------------------------|
| `WithCorrelationID(id)` | Sets an explicit correlation ID for tracing, logging, ...                      |
| `WithTX(tx)`            | Uses the given transaction for outbox insertion                                |
| `WithImmediate()`       | Bypasses the outbox and publishes directly to the broker                       |
| `WithRoutingKey(key)`   | Routing key (workspace id); required on routed channels, refused on the others |

By default, messages are saved to the outbox table and published asynchronously by the outbox processor, usually within milliseconds of the commit (see [Wake-up on commit](#wake-up-on-commit)). Use `WithImmediate()` only when the message must be sent right away and outbox guarantees are not needed.

### Recording

`SetRecorder` sets a function called with each message as it is saved to the outbox, before it, with its transaction (nil without one). Its error fails the publication. [realtime](../realtime/README.md#stored-changes) sets it to store the live changes its clients catch up on. Messages published with `WithImmediate()` are not recorded.

### Sending right after commit

To get both the outbox guarantee and low latency (chat events), publish in the transaction, then call `Flush` with the returned ids once it committed:

```go
id, err := broker.Publish(ctx, broker.ChannelChat, msg, broker.WithTX(tx), broker.WithRoutingKey(workspace.String()))
// ... commit tx
broker.Flush(ctx, id)
```

`Flush` sends the given messages in its own transaction and marks them published. Rows the outbox processor holds are skipped (`FOR UPDATE SKIP LOCKED`), and a message that fails to send stays in the outbox for the processor to retry, without counting as an attempt. While the broker is disconnected, `Flush` sends nothing. Errors are logged, not returned: the processor is the fallback.

If the context contains a request ID (set by the `requestid` middleware), it is automatically used as the correlation ID. An explicit `WithCorrelationID` takes precedence over the auto-detected request ID.

## Receiving

Register handlers for specific message types on a channel:

```go
broker.RegisterHandler("my_handler", broker.ChannelNormal, messages.TypeUserLogin,
    func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
        msg, err := messages.FromEnvelope[*messages.UserLogin](env)
        if err != nil {
            return err
        }
        // handle msg using tx
        return nil
    },
)
```

Every process consumes every channel, unless its fx app adds `broker.OutboxOnly()`. The `init` mode does: it lacks some of the server's handlers, and on the shared queues, a message it handled would be lost for those. Such a process does not connect to the broker. Its messages wait in the outbox, which a running server sends as soon as they are committed, or when it starts. `WithImmediate()` fails there.

All handlers for a message run within a single database transaction. If any handler returns an error, the transaction is rolled back and the message is requeued (Nack). On routed channels, a message that has no handler or whose handler failed is acknowledged and dropped instead: the queue belongs to the instance, so a requeue would loop on it, and routed delivery is at most once (clients catch up from the database).

### Stopping

`DrainOnStop`, invoked after every module of the server so that it stops first, makes the broker handle no more messages and waits up to 2 s for those being handled. Only then do the modules unregister their handlers: a message handled by only some of them would be lost for the others. The messages received meanwhile are held, and given back when the broker stops, for another instance to handle.

## Outbox

The outbox processor runs on a configurable ticker, whenever new messages are committed (see below), and when the connection to the broker is back after it was lost. While the driver is disconnected, it does nothing. Otherwise, it:

1. Begins a transaction.
2. Fetches a batch of unsent messages (`SelectOutboxToSend`, `FOR UPDATE SKIP LOCKED`: processors woken together share the batch instead of waiting for each other).
3. For each message, calls `Sender.Send()`.
4. On success: marks the message as published.
5. When the broker is unavailable: leaves the message as it is, and the rest of its channel for the next run; the whole batch once the driver is disconnected.
6. When the broker refused the message: counts the attempt and sets when to try again (`UpdateOutboxRetry`), or marks the message as fatal (`UpdateOutboxFatal`) on a permanent failure or after the last retry.
7. Commits the transaction.

### Wake-up on commit

`SaveToOutbox` notifies the `broker_outbox` Postgres channel in the same transaction (`NotifyOutbox`). Postgres delivers a notification only when its transaction commits (right away without one), so a processor never wakes for a message it cannot see yet, nor misses one. Each instance listens on a dedicated connection taken from the write pool (closed rather than returned when it fails, then retried every 5 s) and runs the processor on each notification; wakes coalesce. A message written in a transaction therefore goes out a few milliseconds after the commit without any `Flush`, and the ticker stays as the fallback. Without a pool to take a connection from (tests), only the ticker runs.

### Error handling

What `Sender.Send` returns decides:

- `ErrUnavailable` — the broker cannot be reached, or cannot take messages now. No attempt is counted: an outage, however long, only delays the messages. They leave when the connection is back.
- `ErrPermanent` — the message will never succeed; marked fatal immediately.
- Any other error — the broker refused the message. It is sent again after 10 s, then 20 s, 40 s and so on (10 minutes at most), up to `BROKER_OUTBOX_MAX_RETRY` times, then marked fatal. The delay (`retry_at`) holds even when new messages wake the processor. The other messages do not wait for it.

A message given up is logged at error level, with its id, type, channel and last error. Delivery is at least once: a message whose connection was lost before the broker confirmed it is sent again.

The RabbitMQ driver [connects again](#rabbitmq-connection) by itself. The Service Bus one finds out that the namespace is back from its probe or its receivers.

### Retention

Once a row is `published_at` (success) or `fatal` (the broker refused it for good), it stays in the table for diagnostic purposes. The [`broker/cleaner`](./cleaner) sub-package runs an hourly sweep that drops rows whose `created_at` is older than the configured retention. Default retention is **30 days**, configurable via the `broker.outbox.retention_days` setting (uint16, validator forbids 0). In-flight rows (`published_at IS NULL AND fatal IS FALSE`) are kept regardless of age, so messages survive an outage of the broker, however long. Errors during a sweep are logged and swallowed so the loop keeps running. Tests can drive a single pass without the ticker by calling `cleaner.Instance.CleanupOnce`.

| Setting                        | Type     | Default | Description                                                            |
|--------------------------------|----------|---------|------------------------------------------------------------------------|
| `broker.outbox.retention_days` | `uint16` | `30`    | Days a published or fatal outbox row is kept before automatic deletion |

The cleaner lives in a sub-package because the retention value is exposed as a [`settings`](../settings/README.md) entry, and `settings` already depends on `broker` for publishing setting-update events — adding the reverse direction directly on the broker package would create a dependency cycle. Wire it in `main.go` alongside `broker.Module`:

```go
fx.New(
    broker.Module,
    brokerCleaner.Module,
    // ...
)
```

### Metrics

The outbox's [metrics](../metrics/README.md), declared in [metrics.go](metrics.go) (`bp_broker_outbox_...`):

| Metric                   | Type      | Labels              | Description                                                                |
|--------------------------|-----------|---------------------|----------------------------------------------------------------------------|
| `saved_total`            | counter   | `channel`           | Messages saved to the outbox; their transaction may still roll back        |
| `sent_total`             | counter   | `channel`, `via`    | Messages sent to the broker: by the `processor`, a `flush`, or `immediate` |
| `retries_total`          | counter   | `channel`           | Sends that failed and will be retried                                      |
| `failed_total`           | counter   | `channel`, `reason` | Messages given up: `permanent` error, or refused past `max_retries`        |
| `runs_total`             | counter   | `trigger`           | Processing runs: on the `ticker`, or woken by a `notify` or a `reconnect`  |
| `run_duration_seconds`   | histogram |                     | Time a processing run takes                                                |
| `run_messages`           | histogram |                     | Messages a run took, when it took any                                      |
| `pending`                | gaugefunc |                     | Messages waiting to be sent, read from the database when scraped           |
| `oldest_pending_seconds` | gaugefunc |                     | Age of the oldest of them                                                  |

The two gauges read the outbox once per second at most, and are the same on every instance: read them with `max()`. A growing `oldest_pending_seconds` means messages are stuck (no processor running, or a broker down); a growing `failed_total` means messages are lost.

### Other metrics

Received messages, the connection and the outbox cleaner have [metrics](../metrics/README.md) too, declared in [metrics.go](metrics.go) and [cleaner/metrics.go](cleaner/metrics.go) (`bp_broker_<category>_...`).

| Metric                              | Type      | Labels                      | Description                                                                                                                                                                  |
|-------------------------------------|-----------|-----------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `messages_handled_total`            | counter   | `channel`, `type`, `result` | Received messages handled, by message type: `ok`, or `error` when a handler or the transaction failed (the message is given back); messages no handler wants are not counted |
| `messages_handler_duration_seconds` | histogram | `channel`, `type`           | Time the handlers of a received message take, with their transaction, whatever the result                                                                                    |
| `connection_up`                     | gauge     |                             | 1 while the connection to the broker is open, 0 while reconnecting or closed                                                                                                 |
| `connection_reconnections_total`    | counter   |                             | Times the connection was lost then recovered                                                                                                                                 |
| `cleaner_deleted_total`             | counter   |                             | Published or fatal outbox messages deleted by the retention sweep                                                                                                            |

## Envelope

Every message is wrapped in an `Envelope` containing:

| Field           | Type         | Description                    |
|-----------------|--------------|--------------------------------|
| `ID`            | `types.IDV7` | Unique message identifier      |
| `Channel`       | `string`     | Target channel name            |
| `Type`          | `Type`       | Message type                   |
| `Data`          | `[]byte`     | JSON-encoded message payload   |
| `CreatedAt`     | `time.Time`  | Creation timestamp             |
| `CorrelationID` | `NullIDV7`   | Optional correlation ID        |
| `PublishedAt`   | `*time.Time` | Set when published from outbox |
| `RoutingKey`    | `string`     | Routing key on routed channels |

## Configuration

| Env var                         | Type     | Default                    | Description                                                                                               |
|---------------------------------|----------|----------------------------|-----------------------------------------------------------------------------------------------------------|
| `BROKER_DRIVER`                 | string   | `rabbitmq`                 | Broker driver: `rabbitmq` or `servicebus`                                                                 |
| `BROKER_OUTBOX_FREQUENCY`       | uint32   | `10`                       | Outbox processing interval (seconds)                                                                      |
| `BROKER_OUTBOX_COUNT`           | uint32   | `500`                      | Messages per outbox batch                                                                                 |
| `BROKER_OUTBOX_MAX_RETRY`       | uint8    | `3`                        | Retries of a message the broker refuses, before fatal; an outage uses up none                             |
| `RABBIT_SERVERS`                | []string | `amqp://127.0.0.1:5672`    | RabbitMQ server URIs                                                                                      |
| `RABBIT_IDLE_TIMEOUT`           | uint32   | `30`                       | Connection idle timeout (seconds)                                                                         |
| `SERVICEBUS_NAMESPACE`          | string   |                            | With `servicebus`, required: the fully qualified namespace, `<name>.servicebus.windows.net`               |
| `SERVICEBUS_INSTANCE_ID`        | string   | hostname and random suffix | Name of this process's own subscriptions, at most 50 letters, digits, `.`, `-` or `_`; unique per process |
| `SERVICEBUS_MAX_DELIVERY_COUNT` | int32    | `10`                       | Deliveries of a message before Service Bus dead-letters it (1 to 2000)                                    |

## RabbitMQ connection

When its connection is lost, the RabbitMQ driver tries to connect again for as long as it takes, to any of `RABBIT_SERVERS`, waiting 1 s at first and 45 s at most between two attempts. On the new connection, it declares the exchanges and queues, binds them (routed queues to the keys subscribed), and makes the publishers and consumers. `Connected` is true only once all of that is done, so nothing leaves the outbox before the queues that receive it are back, even when the server lost its data. When a publisher or a consumer fails while the connection is open (its exchange or queue was deleted, for example), the driver closes the connection and starts again the same way.

Messages that were being handled when the connection was lost cannot be acknowledged: on the shared queues, RabbitMQ delivers them again, and their handlers run twice.

A shared queue that no instance consumes for 60 s expires, with the messages it holds. An outage that lasts longer while RabbitMQ keeps running (a network failure, for example) can therefore lose messages that were sent before it and not handled yet. Those still in the outbox are not concerned.

## Azure Service Bus

`BROKER_DRIVER=servicebus` uses an Azure Service Bus namespace (Standard tier is enough: topics and subscriptions). It authenticates with Entra ID only, through `azidentity`'s default credential: workload identity on AKS (`AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_FEDERATED_TOKEN_FILE`), or `az login` on a workstation. Shared access keys are not supported. The identity needs **Azure Service Bus Data Owner** on the namespace: the driver creates its topics, subscriptions and rules at start-up and as workspaces are subscribed, as the RabbitMQ driver declares its exchanges and queues. Creating an entity that exists is not an error, so instances may start together.

| Channel type | Service Bus entities                                                                                                                                                                                        |
|--------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Topic`      | Topic `busypeople/<channel>`, one shared subscription `busypeople` every instance receives from: each message goes to one instance                                                                          |
| `Fanout`     | The same topic, one subscription per instance (`SERVICEBUS_INSTANCE_ID`) with the default match-all rule: every instance gets every message                                                                 |
| `Routed`     | The same topic, one subscription per instance whose default rule (a correlation filter on `Subject` `busypeople:none`) matches nothing. `Subscribe` adds a correlation filter on the message's `Subject`, which carries the routing key; counted as with RabbitMQ |

Outside tools create their own subscription on `busypeople/<channel>`: with the default rule for every workspace, or a correlation filter on `Subject` for one.

| Behaviour            | Service Bus                                                                                                                                                                                                                                           |
|----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Ack                  | Completes the message                                                                                                                                                                                                                                 |
| Nack                 | Abandons it: Service Bus delivers it again, and dead-letters it after `SERVICEBUS_MAX_DELIVERY_COUNT` deliveries (RabbitMQ requeues forever)                                                                                                          |
| Bad envelope         | Dead-lettered (reason `unparseable envelope`), logged; RabbitMQ discards it                                                                                                                                                                           |
| Slow handlers        | Messages are locked one minute; the driver renews the lock every 30 seconds until the message is settled. A renewal that fails (lock lost) is logged, and the message is delivered again: its handlers run twice                                      |
| Backpressure         | The driver takes at most 10 messages at once, and waits for room in its channel instead of requeuing                                                                                                                                                  |
| Own subscriptions    | Deleted when the process stops; those of a process that died are deleted by Service Bus after **5 idle minutes**, its minimum (RabbitMQ's queues expire after 60 s)                                                                                   |
| Shared subscriptions | Kept: messages wait in them while no instance runs (RabbitMQ's shared queues expire after 60 s unused)                                                                                                                                                |
| Message size         | The Standard tier caps a message at 256 KiB: an envelope over 240 KiB is refused as `ErrPermanent`, logged at error level, and the outbox marks it fatal (`failed_total{reason="permanent"}`)                                                         |
| Priorities           | Unchanged: they order the outbox's batches, never the delivery                                                                                                                                                                                        |
| Connection state     | The SDK tells none. `Connected` is the outcome of the last call to Service Bus: a send, a receive, a rule change, or a probe of the namespace every 30 seconds. `connection_up` follows it, and `connection_reconnections_total` counts each recovery |

Limits worth knowing ([quotas](https://learn.microsoft.com/en-us/azure/service-bus-messaging/service-bus-quotas)): 100,000 correlation filters per topic, all subscriptions together (each instance's default rule included), so the workspaces subscribed by all instances on one routed channel must stay under it; 2,000 SQL filters per topic (the driver adds none: fanout subscriptions keep the match-all default rule, one per instance); 2,000 subscriptions per topic; 1,000 concurrent connections per Standard namespace (each process opens one); a 5-minute lock at most; 256 KiB per message. On the Standard tier, SQL filters and match-all rules cost throttling credit on every message of their topic, correlation filters do not. A message sent to a routed topic whose subscriptions all filter it out is dropped, which is not an error, as with RabbitMQ.

`Test_RabbitMQ_Live_...` cut the connection to a real RabbitMQ, for the time `BP_TEST_OUTAGE` tells, and send it a message it refuses, when `BP_TEST_RABBIT_URL` (a throwaway server) and `BP_TEST_DATABASE_URL` are set.

`Test_ServiceBus_Live` runs a round trip against a real namespace when `BP_TEST_SERVICEBUS_NAMESPACE` names one (it uses its own subscription and deletes it). The Service Bus emulator supports neither Entra ID nor runtime management, so the other tests use mocks.

## Health check

`CheckHealth`, registered as the `broker` check of the [readiness](../health/README.md), reads the driver's connection state and the outbox's backlog (on the write database). Messages go through the outbox, so a disconnected broker only delays them while the outbox works. During an outage, the oldest pending message ages, so the check turns `red` after that time, until the messages have left. The outbox is late when its oldest pending message is `health.broker.outbox_max_age` old, a [health setting](../health/healthsettings/README.md) of one minute by default:

| Connection | Outbox              | Status   |
|------------|---------------------|----------|
| Up         | Read, not late      | `green`  |
| Up         | Late, or unreadable | `yellow` |
| Down       | Read, not late      | `yellow` |
| Down       | Late, or unreadable | `red`    |

`EvaluateHealth` holds this table. `Driver.Connected` tells the connection state; the RabbitMQ driver follows it from the client's status changes, and is connected again once its queues, publishers and consumers are set up, the [Service Bus driver](#azure-service-bus) from the outcome of its calls.

## fx integration

```go
fx.New(
    broker.Module,
    // ...
)
```

The module creates the driver `BROKER_DRIVER` names, declares exchanges and queues for all channels, starts consumer goroutines, and launches the outbox ticker. On stop, it unregisters all handlers, cancels the running context, stops the outbox ticker, and closes the RabbitMQ connection.
