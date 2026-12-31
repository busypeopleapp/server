# integrationevents

Publishes the changes of a workspace its integrations may hear about (a task updated, a message posted, a page saved...), for the [integrations](../integrations/README.md) package to turn into the events of the integrations allowed to see them. It is a leaf package: the areas that make the changes call it without depending on `integrations`, which depends on several of them.

## Publishing

`Publish(ctx, tx, Change)` writes an `IntegrationSource` [broker](../broker/README.md) message to the outbox in the change's transaction (`tx`; nil publishes on its own), on the normal channel: it leaves only once the change commits, and the `integrations_events` handler takes it once, retried on failure. A `Change` names:

| Field       | Description                                                                                                                                                                              |
|-------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Workspace` | Where it happened; zero for a task's, then read from its project (`Scope`) in the transaction                                                                                            |
| `Type`      | The integration event: `TaskCreated` (`task.created`), `MessageUpdated` (`message.updated`)...                                                                                           |
| `Actor`     | Who made it; nil for the user of the context (a REST request's), if any                                                                                                                  |
| `NoActor`   | No user made it, whoever the context names: a guest, who may use the browser of a signed-in member                                                                                       |
| `Scope`     | What holds the object: its project, chat or calendar                                                                                                                                     |
| `Object`    | What changed                                                                                                                                                                             |
| `Users`     | The users it is about: members added to or removed from a chat, people invited to a calendar event, members newly mentioned (`BotMentioned`), the bot of a call                          |
| `Changes`   | What an update changed: an activity's detail, or `ChangeArchived`, `ChangeCompleted`, `ChangeClosed`, `ChangeContent`, `ChangeName`, `ChangeLocation`, `ChangeTrashed`, `ChangeRestored` |
| `Data`      | The object, when the change has it at hand (a chat message, a file, a `Mention`, what a bot is told of a call), encoded as JSON                                                          |

Nothing is written for a workspace without integrations in place: whether it has any is read on the primary (an integration just added is seen at once) and cached (`ListeningKey`, 10 minutes when it has, 1 minute when not), and [integrations](../integrations/README.md) drops the key when its integrations change. When the cache and the database cannot tell, the change is published: the handler filters anyway.

### Mentions

`BotMentioned` (`bot.mentioned`) tells the members a message or a comment newly mentions (`Users`, its author left out): those that are an integration's bot are asked. Its `Data` is a `Mention`: where (`MentionInMessage`, `MentionInTaskComment`, `MentionInPageComment`), the text (Markdown, member mentions written `<@user id>`), every member mentioned, the author, and for a message the thread to answer in and the message, for a comment its thread and itself. `Scope` and `Object` are the chat and the message, the project and the task, or the page (no scope).

## Taps

One tap per area, each in the transaction of the change:

| Area                                | Where                                                                                 | Changes                                                                                                                    |
|-------------------------------------|---------------------------------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------|
| [projects](../projects/README.md)   | `RecordActivity`, for task and sub-task activities                                    | `task.created`, `task.updated` (one per activity), `task.commented`, `task.deleted`                                        |
| [chats](../chats/README.md)         | `Send`, `EditMessage`                                                                 | `bot.mentioned` (members a message newly mentions, never in an encrypted one)                                              |
| [chats](../chats/README.md)         | `UseAction`                                                                           | `message.action` (someone used a callback of a bot's message; `Users` is that bot)                                         |
| [chats](../chats/README.md)         | `OpenForm`, `SubmitForm`                                                              | `form.opened`, `form.submitted` (a [form](../chats/README.md#forms) of a bot; `Users` is that bot)                         |
| [documents](../documents/README.md) | Comments of pages and tasks created or edited                                         | `bot.mentioned` (members a comment newly mentions)                                                                         |
| [chats](../chats/README.md)         | The chat log (`writeEvent`)                                                           | `message.created`, `message.updated`, `message.deleted` (never encrypted ones), `chat.member_added`, `chat.member_removed` |
| [chats](../chats/README.md)         | [Bots in calls](../chats/README.md#bots-in-calls)                                     | `call.invited`, `call.consent_changed`, `call.bot_removed`, `call.ended`, each for the bot it names                        |
| [documents](../documents/README.md) | Pages created, renamed, moved, trashed, restored, versions saved, comments, approvals | `page.created`, `page.updated`, `page.commented`, `page.approved`                                                          |
| [calendars](../calendars/README.md) | Events created or changed, invitations                                                | `event.created`, `event.updated`, `event.invited`                                                                          |
| [files](../files/README.md)         | Library files ready or deleted                                                        | `file.created`, `file.deleted`                                                                                             |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_integrationevents_changes_...`).

| Metric            | Type    | Labels  | Description                                                                                     |
|-------------------|---------|---------|-------------------------------------------------------------------------------------------------|
| `published_total` | counter | `event` | Changes published; counted when written to the caller's transaction, so a rollback still counts |
| `skipped_total`   | counter | `event` | Changes not published, their workspace having no integration                                    |

## Dependencies

| Dependency                                     | Description                                 |
|------------------------------------------------|---------------------------------------------|
| [`Broker`](../broker/README.md)                | `IntegrationSource` messages, in the outbox |
| [`cachestore.Storer`](../cachestore/README.md) | Whether a workspace has integrations        |
| [`db.Handler`](../db/README.md)                | The same, and a task's workspace            |
| `*zap.Logger`                                  | Structured logging                          |
