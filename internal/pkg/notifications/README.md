# notifications

Members' notifications: what happened that concerns them (a mention, a reminder...), in their inbox, told live by [realtime](../realtime/README.md#notifications). Served over REST by the [notifications resource](../rest/resources/notifications/README.md).

## Notifications

A notification belongs to a member in a workspace (`notifications`). It tells what happened as a `kind`, `<domain>.<what>` (`document.mention`), and what it concerns as identifiers (`data`, a JSON object), never names or content: clients read them back through the API, which applies each reader's access. It may name its `actor`.

| Method        | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
|---------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Notify`      | Notifies members, in the caller's transaction, but the actor (`NotifyParams.Actor`) and [integrations'](../integrations/README.md) bots (no inbox: a bot hears what concerns it as events). With a `Key`, each member is notified once under it: one already notified is left out, or, with `Refresh`, has that notification refreshed (new data and actor, now, unread, not emailed), so it stays one notification, up to date. Publishes a `NotificationCreated` to those notified, on `ChannelNotifications` |
| `List`        | A member's notifications in a workspace, newest first (unread ones only when asked), with their total                                                                                                                                                                                                                                                                                                                                                                                                           |
| `UnreadCount` | How many of a member's notifications in a workspace are unread                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `MarkRead`    | Marks a member's notifications read: some, or all of them                                                                                                                                                                                                                                                                                                                                                                                                                                                       |

## Email digest

Members are told by email about their unread notifications, per workspace (`notifications_email_prefs`, `GetEmailPrefs` / `SetEmailPrefs`):

| Mode              | When                                                                                                                                                                                                                                      |
|-------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `daily` (default) | Once a day, after `daily_time` (`HH:MM`, 08:00 by default) in the member's time zone, else the workspace's (`general.time_zone`), else UTC, listing everything unread up to then                                                          |
| `batched`         | At most `batched_per_day` emails a day (1 to [`MaxBatchedPerDay`](digest.go), 4 by default), spaced 24 h / that apart, about notifications unread for [`EmailBatchDelay`](digest.go) (15 min); none while the member is online (presence) |
| `off`             | None                                                                                                                                                                                                                                      |

`SendEmails` runs every 5 minutes under `db.RunExclusive("notifications.emails")`, and does nothing while mailing is off. An email ([`mails.NotificationsDigest`](../mailing/mails/notifications_digest.go)) lists the latest 10 unread notifications not emailed yet, created within 48 hours, with their total; each notification is emailed once (`emailed_at`). A notification reads as a row through the describer its domain registered for its kind (`RegisterDescriber`), which receives the display name of its actor (empty without one) and returns an [`EmailLine`](digest.go): the sentence, the part of it to stress (a page or event name), the kind of row (its marker color) and where it happened; the row's time is the notification's, in the member's time zone. A kind without a describer counts but is not listed.

## Live notifications

`Notify` writes a [`NotificationCreated`](../broker/messages/notification_created.go) to the outbox on `ChannelNotifications`, routed by workspace, in the caller's transaction: the notified members and the kind. [realtime](../realtime/README.md#notifications) sends them a `notification` frame once it commits.

`MarkRead` writes a [`NotificationsRead`](../broker/messages/notifications_read.go) the same way when it marked any, in the transaction that marks them: the member and the ids, none for all. Their devices get a `notifications.read` frame, live or when they [catch up](../realtime/README.md#catch-up).

## Metrics

Declared in [metrics.go](metrics.go) (`bp_notifications_notifications_...`).

| Metric               | Type    | Labels | Description                                                                                            |
|----------------------|---------|--------|--------------------------------------------------------------------------------------------------------|
| `created_total`      | counter | `kind` | Notifications created, by kind; counted when written, so one whose transaction rolls back still counts |
| `digests_sent_total` | counter | `mode` | Email digests queued, by mode: `batched` or `daily`                                                    |

## Dependencies

| Dependency                      | Description        |
|---------------------------------|--------------------|
| [`Broker`](../broker/README.md) | Live notifications |
| [`db.Handler`](../db/README.md) | The notifications  |

## fx integration

```go
fx.New(
    notifications.Module,
    // ...
)
```
