# integrations

Integrations are third-party services a workspace's admins add, each with its bot: a member of the workspace that acts for the integration. An integration publishes a manifest; an admin adds it from its URL, approves what it asks for (scopes and events), then sets it up on the integration's own page, which gets its credentials through a single-use code. The integration then calls the API with access tokens (OAuth client credentials at the [workspace's token endpoint](../oauthserver/README.md)). The [integrations resource](../rest/resources/integrations/README.md) serves all of it to the web app and the integrations.

This package covers adding, setting up, updating and removing integrations, the API calls made with their tokens (their rate limit and history), and their [events](#events): stored for each integration, delivered to its webhook when its manifest names one, and live on the realtime WebSocket (see [WebSocket](#websocket)).

Integrations written in Go use the [SDK](../../../pkg/integration/README.md) (`pkg/integration`, a Go module of its own): it serves the manifest and the setup page, gets the tokens, checks the webhooks, keeps the WebSocket open, and answers mentions. Its fake server (`integrationtest`) follows what this package and its routes answer: a change to the setup exchange, the tokens, the webhooks' headers or signature, the realtime frames or close codes, or the events' payloads must be made there too.

## Switches

An integration works only while three switches are on, checked in this order (`Availability`, which answers an `*UnavailableError` naming the switch off, wrapping `ErrUnavailable`):

| Switch    | Where                                                                                  | Default |
|-----------|----------------------------------------------------------------------------------------|---------|
| Instance  | [Instance setting](../settings/README.md) `integrations.enabled`                       | off     |
| Plan      | [Plan feature](../plans/README.md) `integrations`                                      |         |
| Workspace | [Workspace setting](../workspacesettings/README.md) `integrations.enabled` (`Feature`) |         |

When one is off, nothing is deleted: the integrations are listed as stopped, and adding one, a setup exchange (`Exchange`) and their tokens (`IssueToken`, `Authenticate`) are refused.

While the instance switch is off, the workspace setting is reported as unavailable (`UnavailableInstance`) and reads as `false`, and turning it on is refused; the workspace's choice is kept, and comes back with the instance switch.

## Limits

| Workspace setting (`integrations`) | Default | Max    | Plan limit          | Description                             |
|------------------------------------|---------|--------|---------------------|-----------------------------------------|
| `integrations.max`                 | 10      | 100    | `integrations`      | Integrations in place                   |
| `integrations.calls_per_minute`    | 600     | 6000   | `integration_calls` | API calls of an integration, per minute |
| `integrations.webhook_backlog`     | 1000    | 100000 | `integration_queue` | Webhook deliveries waiting              |

The plan limit caps the workspace setting. Adding one past `integrations.max` is `ErrLimit`.

## Manifest

A JSON object, at most 64 KiB, fetched by [`oauth.HTTPFetcher`](../oauth/README.md#clients) (https only, public addresses only, no redirect; see [Local integrations](#local-integrations) for development):

| Field               | Required       | Rules                                                                                                                        |
|---------------------|----------------|------------------------------------------------------------------------------------------------------------------------------|
| `name`              | yes            | 1 to 64 characters: the bot's name; its handle is made from it                                                               |
| `description`       | yes            | A [localized text](#localized-texts), at most 500 characters per locale                                                      |
| `summary`           |                | A [localized text](#localized-texts): a one-line tagline, at most 120 characters per locale                                  |
| `logo_url`          |                | https: the logo of the integration and its bot. PNG, JPEG, WebP, GIF or ICO (not SVG), 256 KiB, 4 megapixels at most         |
| `homepage_url`      | yes            | https: its site                                                                                                              |
| `documentation_url` |                | https: how to use it                                                                                                         |
| `changelog_url`     |                | https: its changes                                                                                                           |
| `terms_url`         | yes            | https: its terms of service                                                                                                  |
| `privacy_url`       | yes            | https: its privacy policy                                                                                                    |
| `license`           |                | An SPDX license expression (`MIT`, `MIT OR Apache-2.0`), at most 256 characters; absent or `null` when not open source       |
| `source_url`        | with `license` | https: its source code                                                                                                       |
| `publisher`         | yes            | `{name, email, url}`: `name` 1 to 64 characters, `email` a bare address, `url` https and optional                            |
| `support`           | yes            | `{url, email}`: at least one, `url` https, `email` a bare address                                                            |
| `categories`        |                | At most 3 of `communication`, `productivity`, `project_management`, `developer_tools`, `automation`, `analytics`, `other`    |
| `screenshots`       |                | At most 5 `{url, caption}`: `url` https, `caption` a [localized text](#localized-texts) of at most 200 characters per locale |
| `pricing`           |                | `free`, `freemium` or `paid`                                                                                                 |
| `data_location`     |                | The countries it keeps its data in: ISO 3166-1 alpha-2 codes (`FR`, `US`), at most 20                                        |
| `setup_url`         | yes            | https: where admins set the integration up                                                                                   |
| `settings_url`      |                | https: where admins change its own settings, on its site ([Settings](#settings))                                             |
| `webhook_url`       |                | https: where [events are delivered](#webhooks)                                                                               |
| `scopes`            | yes            | At least one of [the scopes](#scopes)                                                                                        |
| `events`            |                | [Events](#scopes) the scopes allow                                                                                           |
| `direct_chats`      |                | `open` (the default) or `read_only`: whether people may write to its bot in a direct chat ([Bots](#bots))                    |

URLs carry no credentials nor fragment. Problems answer a `*ManifestError` listing them (wrapping `ErrInvalidManifest`); an unreachable manifest is `ErrUnreachable`. `Digest` is the SHA-256 of the normalized manifest: an admin adds or approves the manifest they saw, by its digest (`ErrManifestChanged` otherwise).

### Localized texts

`description`, `summary` and the screenshots' `caption` are objects of a text per locale code: `{"en_US": "Takes notes", "fr_FR": "Prend des notes"}`. `en_US` is required. Texts are trimmed and empty ones dropped; locales the server does not know (well-formed, such as `de_DE`) are dropped too, so an integration may add a locale before the server does. `LocalizedText.Resolve` gives the text of a locale, else the `en_US` one: the REST API answers in the request's locale.

### Manifests from before

The manifests of v0.9.0 had a plain text `description`, and could lack the fields required since (`description`, `homepage_url`, `terms_url`, `privacy_url`, `publisher`, `support`). A migration turned the stored descriptions into `{"en_US": ...}`; the other fields stay missing in the stored manifests until their integration publishes a new one. Until then, fetching it again finds it invalid: the approved one stays and the admins get the `integration.manifest_warning` notification, as for any [invalid manifest](#updates).

## Scopes

`tasks`, `chats`, `pages`, `calendars` and `files`, each with `:read` and `:write`, and `calls:read` (bots only listen to calls); a write scope includes its read scope (`Grants`). Each event needs the read scope of its area (`task.*` needs `tasks:read`, `file.*` needs `files:read`); `bot.mentioned` needs any read scope in the manifest, and each mention the read scope of where it is (`chats:read` for a message, `tasks:read` for a task comment, `pages:read` for a page comment); the `installation.*` events need none.

## Bots

Adding an integration creates its bot: a [user](../users/README.md) of kind `bot`, active, without password, its email made up on `bots.invalid` (the [outbox](../mailing/README.md) never sends to it). The bot joins the workspace through [`AddBot`](../workspaces/README.md), which counts it in no quota, joins no channel and sends no welcome mail. Its name is the manifest's name; its handle, unique among the workspace's integrations, is made from it (`claude`, then `claude-2`, and so on).

A bot has no inbox: [notifications](../notifications/README.md) and chat emails leave it out; what concerns it reaches its integration as events. People ask it something by mentioning it ([`bot.mentioned`](#mention)); `Mentionable` tells whether that reaches it (in place, set up, hearing `bot.mentioned`), and the member routes give it as `bot.mentionable` for mention suggestions.

A bot takes part in [calls](../chats/README.md#bots-in-calls) when its manifest asks for `call.invited`, with `calls:read`. `CanJoinCalls` tells whether it may be invited (in place, set up), and the member routes give it as `bot.can_join_calls`. The [`Directory`](directory.go) (`DirectoryModule`) finds such bots among members (`CallBots`, `CallBot`), none while integrations are off: it is apart from `Instance` for the chats and the calendars, which `Instance` depends on.

People cannot write to a bot whose manifest says `"direct_chats": "read_only"` in their direct chat with it, nor call it: it only sends (`OnlySends`; see [chats](../chats/README.md#bots-that-only-send)). The member routes give it as `bot.direct_chats_read_only`. It applies to its direct chats only, those open already included, as soon as the manifest is fetched: like any change that adds no scope, no admin has to approve it. A manifest saying `open` is stored as one saying nothing.

The messages of a bot may carry [actions](../chats/README.md#actions). `HearsActions` tells whether its callbacks reach it (in place, set up, hearing `message.action`), and `HearsForms` its [forms](../chats/README.md#forms) (`form.submitted`, and `form.opened` for a button without its form). For the chats, `Directory.BotIntegration` gives the integration of a bot, whatever its state, and `Directory.Availability` whether integrations are on.

Admins cannot manage a bot as a person (admin rights, names, picture, invitation, removal): its integration does. A removed integration's bot leaves the workspace, and what it wrote stays its own, shown as a removed bot; its direct chats become read-only. Adding the same manifest URL again brings back the same integration and bot, and opens these chats again with the members still there; when someone took its handle meanwhile, it gets a new one (mentions keep working: they store the id).

## Flow

1. `Preview` fetches and checks a manifest, adding nothing. It fetches the logo too, for the admin to see: a PNG of 128 px at most, neither stored nor part of the digest. A logo that takes more than 3 seconds, or is not usable, is left out.
2. `Add` fetches it again, checks its digest against the one the admin saw, and adds the integration, waiting for its setup (`setup_pending`).
3. `SetupRedirect` gives the manifest's `setup_url` with `code` (single use, 5 minutes), `installation` (the integration's id), `api_url` and `return_url` (its page in the web app). It may be asked again until the setup ends.
4. The integration's server calls `Exchange` with the code: it gets its client secret (stored as SHA-256), its signing secret (derived from `SETTINGS_KEY` and a generation, never stored), its token URL, workspace, bot, scopes and events. The integration is then `active`. Each exchange replaces both secrets and drops the tokens.
5. `IssueToken` (the `client_credentials` grant) gives it an access token of an hour; `Authenticate` reads one.

`RotateSecret` drops the secret and tokens at once: the integration stops until it is set up again. `Remove` drops them too, and removes its bot from the workspace.

### Without a browser

`Put(ctx, workspace, manifestURL)` has an integration in place and set up in a workspace that a [SaaS manages](../saas/README.md#integrations), without an admin. It may be called again safely:

| The workspace                 | What `Put` does                                                            |
|-------------------------------|----------------------------------------------------------------------------|
| Does not have it              | Adds it, with the scopes and events its manifest asks for, then sets it up |
| Has it, waiting for its setup | Sets it up                                                                 |
| Has it, active                | Nothing, even while integrations are off                                   |
| Removed it (`RemovedAt`)      | Nothing: an admin removed it, `Put` never brings it back                   |

Nobody is behind it: `added_by` and the actor of its admin log entries are null. The workspace switch is turned on when nobody ever set it; an admin who turned it off keeps it off (`ErrUnavailable`), which is why the setting is registered with [`KeepDefault`](../workspacesettings/README.md). The errors are those of `Preview`, and `ErrSetupFailed` (a `*SetupError`). Two calls at once add it once.

To set it up, the server posts to the `setup_url` a JSON object of what the browser brings (`code`, `installation`, `api_url`, `return_url`), as a webhook: https and public addresses only (anywhere with `integrations.allow_local`, whatever `integrations.allow_private_webhooks` says), no redirect followed, 10 seconds at most. The integration calls `Exchange` before it answers, so nothing is locked meanwhile. Only a `204`, with the code exchanged, is a success. Otherwise the integration may not have kept its credentials, and the setup is undone, even when the caller is gone:

- the code no longer works, not even for an exchange under way;
- the credentials that code gave are dropped, and the integration waits for its setup again (`setup_pending`): the next `Put` runs it;
- the setup an admin finished meanwhile stays: undoing compares the client secret, which the exchange of such a code derives from the code and `SETTINGS_KEY` rather than drawing it.

The code never replaces a setup already done: of two calls that set an integration up at once, one succeeds and the other fails with `ErrSetupFailed`, and calling again finds it active. While a call waits for the integration's answer, another one may find it active, before the first undoes it.

### Settings

An integration with a `settings_url` has settings of its own, on its site, which a workspace admin opens from BusyPeople:

1. `SettingsRedirect` gives the `settings_url` with `code` (single use, 5 minutes), `installation`, `api_url` and `return_url`, as the setup's. Refused without a `settings_url` (`ErrNoSettings`), before the setup is done (`ErrNotSetUp`) and while integrations are off (`ErrUnavailable`); `Integration.CanOpenSettings` tells the first two.
2. The integration's server calls `ExchangeSettings` with the code and its access token: it gets who the admin is (id, name, effective language and time zone) and the `return_url`.

The exchange changes nothing: the secrets, the tokens and the state stay. `ErrInvalidCode` refuses a code that is unknown, expired, used, or whose admin is no longer an active admin of the workspace, and one given with the token of another integration, which does not use it up. Two exchanges at once give the admin to one of them. The code is stored hashed, apart from the setup codes: neither works as the other. The code and the redirect are never logged.

Like the other URLs, a new `settings_url` applies as soon as the manifest is read again, without an approval.

## API calls

An integration calls the REST API with its access token, as its bot. The [auth middleware](../rest/middlewares/auth/README.md#integration-tokens) reads the token (`Authenticate`), counts and records the call; the routes open to integrations declare the scope they need ([`route.WithScope`](../rest/route/README.md#integration-scopes)). `WithAccess` and `GetAccess` carry the token's `Access` (integration, workspace, bot, scopes) in a request's context; `Access.Grants(scope)` tells whether it holds a scope.

### Routes open to integrations

Each resource's README lists its routes open to integration tokens: [chats](../rest/resources/chats/README.md#integrations), [documents](../rest/resources/documents/README.md#integrations), [calendars](../rest/resources/calendars/README.md#integrations), [files](../rest/resources/files/README.md#integrations), [realtime](../rest/resources/realtime/README.md#integrations) (`POST /realtime/tickets`, any integration) and [workspaces](../rest/resources/workspaces/README.md#integrations). The projects routes open to them:

| Method | Path                                                                     | Scope         |
|--------|--------------------------------------------------------------------------|---------------|
| GET    | `/projects`                                                              | `tasks:read`  |
| GET    | `/projects/{id}/activities`                                              | `tasks:read`  |
| GET    | `/projects/{id}/activities_count`                                        | `tasks:read`  |
| GET    | `/projects/{id}/boards/{board_id}`                                       | `tasks:read`  |
| GET    | `/projects/{id}/boards/by_slug/{slug}`                                   | `tasks:read`  |
| GET    | `/projects/{id}/boards`                                                  | `tasks:read`  |
| GET    | `/projects/{id}`                                                         | `tasks:read`  |
| GET    | `/projects/by_slug/{slug}`                                               | `tasks:read`  |
| GET    | `/projects/{id}/members`                                                 | `tasks:read`  |
| GET    | `/projects/{id}/milestones/{milestone_id}`                               | `tasks:read`  |
| GET    | `/projects/{id}/milestones`                                              | `tasks:read`  |
| GET    | `/projects/my`                                                           | `tasks:read`  |
| GET    | `/projects/tasks/mine`                                                   | `tasks:read`  |
| GET    | `/projects/tasks/search`                                                 | `tasks:read`  |
| GET    | `/projects/{id}/sprints/{sprint}`                                        | `tasks:read`  |
| GET    | `/projects/{id}/sprints`                                                 | `tasks:read`  |
| GET    | `/projects/{id}/tasks/{task_id}`                                         | `tasks:read`  |
| GET    | `/projects/tasks/by_number/{number}`                                     | `tasks:read`  |
| GET    | `/projects/{id}/task-statuses`                                           | `tasks:read`  |
| GET    | `/projects/{id}/tasks`                                                   | `tasks:read`  |
| GET    | `/projects/{id}/labels`                                                  | `tasks:read`  |
| GET    | `/projects/{id}/tasks/{task_id}/threads`                                 | `tasks:read`  |
| PATCH  | `/projects/{id}/tasks/{task_id}`                                         | `tasks:write` |
| PATCH  | `/projects/{id}/tasks_batch`                                             | `tasks:write` |
| POST   | `/projects/{id}/tasks`                                                   | `tasks:write` |
| PUT    | `/projects/{id}/tasks/{task_id}/archived`                                | `tasks:write` |
| PUT    | `/projects/{id}/tasks/{task_id}/closed`                                  | `tasks:write` |
| PUT    | `/projects/{id}/tasks/{task_id}/completed`                               | `tasks:write` |
| PUT    | `/projects/{id}/tasks/{task_id}/position`                                | `tasks:write` |
| POST   | `/projects/{id}/tasks/{task_id}/threads`                                 | `tasks:write` |
| POST   | `/projects/{id}/tasks/{task_id}/threads/{thread_id}/comments`            | `tasks:write` |
| PATCH  | `/projects/{id}/tasks/{task_id}/comments/{comment_id}`                   | `tasks:write` |
| DELETE | `/projects/{id}/tasks/{task_id}/comments/{comment_id}`                   | `tasks:write` |
| PUT    | `/projects/{id}/tasks/{task_id}/comments/{comment_id}/reactions/{emoji}` | `tasks:write` |
| DELETE | `/projects/{id}/tasks/{task_id}/comments/{comment_id}/reactions/{emoji}` | `tasks:write` |

Every other route refuses integration tokens: admin routes, settings, sessions, exports, erasure, plans, the instance, end-to-end encryption, presence, calls (but those of a [bot in one](../rest/resources/callbots/README.md)), notifications, and what only means something to a person (drafts, preferences, read markers, favorites). What a bot writes is authored by the bot.

### Rate limit

`CountCall` counts a call against `integrations.calls_per_minute` (capped by the plan), in windows of a minute shared by every server through the [cache store](../cachestore/README.md) (key `integration_calls:<id>:<window>`). The limit of a workspace is read once a minute and kept in memory. Its `Rate` tells whether the call is allowed, the limit, the calls left and when the window ends; `FirstRefused` marks the first call refused in a window. Without a cache store, calls are not counted.

### Call history

`RecordCall` counts a call in the metrics and queues it, without waiting; a writer started with the module writes the queue in batches (256 calls, or every second), and the calls left when it stops. A full queue (4096 calls) drops the call from the history, counted in `dropped_total`. A call keeps its method, the route's template (never the path called, nor bodies or answers), the scope the route declares, the status, the outcome, its target (the last identifier of the path: its type from the parameter's name, `task` for `{task_id}`, the resource for a plain `{id}`) and its duration. Of the calls refused past the rate limit, only the first of each window is kept.

| Outcome        | When                                                                               |
|----------------|------------------------------------------------------------------------------------|
| `ok`           | An answer below 400                                                                |
| `denied`       | The token does not allow the call: a scope missing, a route closed to integrations |
| `rate_limited` | Past the calls per minute (`429`)                                                  |
| `client_error` | Any other answer from 400 to 499                                                   |
| `server_error` | An answer of 500 or more                                                           |

`Calls` lists an integration's calls, newest first, with their total. The worker deletes the calls older than the instance setting `integrations.calls_retention_days`.

| Instance setting (`integrations`)   | Type     | Default | Validation | Description                   |
|-------------------------------------|----------|---------|------------|-------------------------------|
| `integrations.calls_retention_days` | `uint16` | 30      | 1 to 365   | Days the call history is kept |

### Metrics

Declared in [metrics.go](metrics.go) (`bp_integrations_calls_...`), with no label naming an integration or a workspace:

| Metric                 | Type      | Labels             | Description                                                                         |
|------------------------|-----------|--------------------|-------------------------------------------------------------------------------------|
| `total`                | counter   | `outcome`, `scope` | API calls of integrations; `scope` is the route's scope, `*`, or `none` when closed |
| `duration_seconds`     | histogram | `scope`            | Time to answer them                                                                 |
| `tokens_refused_total` | counter   | `reason`           | Integration tokens refused: `invalid` (unknown or expired) or `off`                 |
| `dropped_total`        | counter   |                    | Calls left out of the history, the queue being full                                 |

## Updates

A worker, every 10 minutes, deletes the expired tokens and the calls past their retention, and fetches each manifest a day old again, 100 at a time (`Refresh` does one). Its name, texts, logo, URLs and the rest of its listing apply at once, as do fewer scopes or events; the handle follows the name. More scopes or events wait for an admin's approval (`Approve`, by digest), the rest applying meanwhile, and the admins get a notification. A failed fetch keeps the manifest, records a warning and tells the admins once. A manifest applied that changes `terms_url`, `privacy_url`, `license` or `publisher` tells the admins too (`integration.terms_changed`); a field the approved manifest did not have, one from [before](#manifests-from-before), tells nothing. The admins' notifications (`integration.update_pending`, `integration.manifest_warning`, `integration.terms_changed`) carry `{integration, name}`. Each change of an integration (added, set up, updated, its logo stored) tells the admins' sockets (`IntegrationChanged`) and, while its bot is a member, every member's, with a `WorkspaceMemberUpdated` marked `bot` (`TouchBot`): clients read the bot's member again.

Logos are fetched and kept like the [OAuth clients' logos](../oauth/README.md#logos): a PNG of at most 256 px, served at `/integrations/<id>/logo?v=<hash>`.

## Events

An event is a change of the workspace an integration hears about. The areas publish their changes through [`integrationevents`](../integrationevents/README.md), in the transaction of the change; the `integrations_events` broker handler (`HandleSource`, on the normal channel, so once per change) turns each into an event for each integration that:

1. is in place and set up (`active`) in the workspace;
2. asks for the event in its manifest, and holds the read scope it needs (`installation.*` events excepted: every integration gets them);
3. works: the [three switches](#switches) are on (no event is stored meanwhile);
4. did not make the change: a bot's own changes are not sent back to its integration;
5. for `bot.mentioned`, is the integration of a bot mentioned (the members the content newly mentions; never through `@channel`, `@here` or a group); for the `call.*` events, is the integration of the bot invited to the call, or in it, whatever else that bot sees;
6. sees what changed as a plain member would: a task of a public project or of a private one its bot is in (a member of the project, or of its [project group](../projects/README.md#inheritance): the effective members, `projects_members`), a chat its bot is a member of, a page it may view, a calendar event it may read unmasked, a file of the library. Never an encrypted (private) chat, nor an encrypted message.

What changed and who sees it are read in the handler's transaction, on the primary (the queries of this package, and [botviews](botviews/README.md) for pages and calendar events), never on the read replica: a change the replica does not have yet is not missed.

| Event                  | Scope                   | From                                                                                                                            | `object`                          |
|------------------------|-------------------------|---------------------------------------------------------------------------------------------------------------------------------|-----------------------------------|
| `task.created`         | `tasks:read`            | A task or sub-task created                                                                                                      | [Task](#task)                     |
| `task.updated`         | `tasks:read`            | A task changed, one event per change (`changes` names it)                                                                       | [Task](#task)                     |
| `task.assigned`        | `tasks:read`            | A task created assigned to the bot, or its assignee changed to the bot                                                          | [Task](#task)                     |
| `task.deleted`         | `tasks:read`            | A task deleted                                                                                                                  | `{id, project}`                   |
| `task.commented`       | `tasks:read`            | A comment on a task                                                                                                             | `{task: Task, thread}`            |
| `message.created`      | `chats:read`            | A message posted in a chat the bot is in                                                                                        | [Message](#message)               |
| `message.updated`      | `chats:read`            | A message edited, or a call message updated                                                                                     | [Message](#message)               |
| `message.deleted`      | `chats:read`            | A message deleted                                                                                                               | [Message](#message)               |
| `message.action`       | `chats:read`            | Someone used a callback, one of the [actions](../chats/README.md#actions) of a message of the bot                               | [Message action](#message-action) |
| `form.opened`          | `chats:read`            | Someone opened a [form](../chats/README.md#forms) of the bot whose button came without it                                       | [Form](#form)                     |
| `form.submitted`       | `chats:read`            | Someone submitted a form of the bot, following its rules                                                                        | [Form](#form)                     |
| `chat.member_added`    | `chats:read`            | Members joined a chat the bot is in (or the bot joined it)                                                                      | `{chat, users}`                   |
| `chat.member_removed`  | `chats:read`            | Members left a chat the bot is in (or the bot left it)                                                                          | `{chat, users}`                   |
| `page.created`         | `pages:read`            | A page created                                                                                                                  | [Page](#page)                     |
| `page.updated`         | `pages:read`            | A page renamed, moved, trashed, restored, or a version of its content saved                                                     | [Page](#page)                     |
| `page.commented`       | `pages:read`            | A comment thread opened, or a reply, on a page                                                                                  | `{page: Page, thread, comment}`   |
| `page.approved`        | `pages:read`            | A version of a page approved, by a member or by a guest (someone from outside the workspace); again when they change their note | `{page: Page, approval}`          |
| `event.created`        | `calendars:read`        | A calendar event created                                                                                                        | [Calendar event](#calendar-event) |
| `event.updated`        | `calendars:read`        | A calendar event changed                                                                                                        | [Calendar event](#calendar-event) |
| `event.invited`        | `calendars:read`        | The bot invited to a calendar event                                                                                             | [Calendar event](#calendar-event) |
| `file.created`         | `files:read`            | A file of the library uploaded (chat files, pictures and backgrounds are not)                                                   | [File](#file)                     |
| `file.deleted`         | `files:read`            | A file of the library deleted                                                                                                   | [File](#file)                     |
| `call.invited`         | `calls:read`            | The bot invited to a call: it has 1 minute to join                                                                              | [Call](#call)                     |
| `call.consent_changed` | `calls:read`            | Someone in the call answered whether the bot gets their audio                                                                   | [Call](#call)                     |
| `call.bot_removed`     | `calls:read`            | The bot no longer in the call, or its invitation over                                                                           | [Call](#call)                     |
| `call.ended`           | `calls:read`            | The call ended, for the bot in it or invited                                                                                    | [Call](#call)                     |
| `installation.updated` | none                    | The integration's scopes or events changed (an update applied or approved)                                                      | [Installation](#installation)     |
| `installation.deleted` | none                    | The integration removed: its last event, sent once (best effort)                                                                | [Installation](#installation)     |
| `bot.mentioned`        | see [Mention](#mention) | The bot mentioned in a message, a task comment or a page comment, or added by an edit                                           | [Mention](#mention)               |

Each event is stored in `integrations_events` with its payload, kept 7 days (`EventRetention`; the worker deletes older ones, 10000 at a time). Its id is a UUIDv7 the database gives under a lock of the integration's row, so an integration's events commit in the order of their ids: its [WebSocket](#websocket) catches up from an event id. Each event stored publishes an `IntegrationEventStored` broker message in the same transaction, for its sockets. A change handled twice (the broker retries) stores its events once: the message id is kept as the event's source.

### Payload

Every event, stored and delivered, is one JSON object:

```json
{
  "id": "0193b8c4-7e2a-7c3d-9f00-5b1e2a3c4d5e",
  "type": "task.updated",
  "time": "2026-12-08T10:42:00.123Z",
  "integration": "<the integration's id>",
  "workspace": "<the workspace's id>",
  "actor": {"id": "<user id>", "kind": "person"},
  "object": { ... },
  "changes": ["status"]
}
```

| Field         | Description                                                                                                                                                                                                                                                                                          |
|---------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `id`          | The event's id (UUIDv7): the same on each delivery attempt, increasing with each event of the integration                                                                                                                                                                                            |
| `type`        | The event                                                                                                                                                                                                                                                                                            |
| `time`        | When the change was made (UTC)                                                                                                                                                                                                                                                                       |
| `integration` | The integration's id (its `installation_id`)                                                                                                                                                                                                                                                         |
| `workspace`   | The workspace's id                                                                                                                                                                                                                                                                                   |
| `actor`       | Who made the change: `kind` is `person` or `bot`; `null` for the system                                                                                                                                                                                                                              |
| `object`      | What changed, below                                                                                                                                                                                                                                                                                  |
| `changes`     | `task.updated`: the field changed (`status`, `assignee`, `due_date`, `milestone`, `sprint`, `labels`, `description`, `parent`, `position`, `archived`, `unarchived`, `completed`, `closed`, `reopened`...). `page.updated`: `name`, `location`, `trashed`, `restored` or `content`. Absent otherwise |

The objects are lean: what an integration needs to act, the rest read through the API.

#### Task

`{id, number, project, parent_task, name, assignee, status, milestone, sprint, due_date, completed_at, closed, archived_at, created_by, created_at, updated_at}`, the names of the REST task output; the optional ones are left out when empty. A closed task (`closed`, done without being completed) has its `completed_at` set too. `task.commented` carries `{task, thread}`, the thread the comment opened (read it through the API).

#### Message

The message as the chats' live events carry it: `{id, chat, seq, author, kind, body, mentions, mention_channel, mention_here, payload, thread_root, reply_to, thread_replies_count, edited_at, deleted_at, deleted_by, created_at, files, pinned, poll, reactions, via_app}`, empty fields left out. Never an encrypted message: those tell the integrations nothing.

#### Message action

`{key, chat, message}`: the callback's key, the chat and the bot's [Message](#message). The `actor` is who used it. Only the bot that wrote the message gets it.

#### Form

| Field                    | Events           | Description                                                                     |
|--------------------------|------------------|---------------------------------------------------------------------------------|
| `form`                   | Both             | The form's id, to answer it: `PUT /forms/{id}`, with `chats:write`, within 60 s |
| `submission`             | Both             | `0` when opened, then 1, 2, 3...: the answer gives it back                      |
| `key`, `chat`, `message` | Both             | The button, and where it is                                                     |
| `locale`, `time_zone`    | Both             | The person's                                                                    |
| `button`                 | `form.submitted` | The submit button pressed                                                       |
| `values`                 | `form.submitted` | What the person filled in, by input id, without what is empty or hidden         |
| `context`                | `form.submitted` | What the integration put in the form                                            |
| `via_app`                | `form.submitted` | The AI app that submitted for the person (`{id, name, logo_uri}`), if any       |

The `actor` is the person. Only the bot of the form gets them.

#### Page

`{id, name, folder, project, created_by, created_at, updated_at, trashed_at, version}`; `version` is the version a content change saved. `page.commented` carries `{page, thread, comment}`. `page.approved` carries `{page, approval}`, `approval` being `{version, user, guest, note, approved_at}`: `user` is the member, or null with `guest`, `{id, name}`, for someone from outside the workspace. Their address is not given, and the event has no actor.

#### Calendar event

`{id, calendar, parent, title, description, location, start, end, all_day, time_zone, busy, status, recurrence, created_by, attendees, created_at, updated_at}`, `attendees` being user ids. A private event the bot would only see masked is not sent.

#### File

`{id, name, mime_type, size_bytes, uploader, created_at}`.

#### Call

Each names the bot's presence in the call (`id`, for the [routes of the bot](../rest/resources/callbots/README.md)) and the `call`:

| Event                  | Object                                                                                                                                                                                      |
|------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `call.invited`         | What `GET /calls/bots/{bot}` returns: `{id, call, started_at, state, invited_by, invited_at, expires_at, kind, chat, task, event, project, participants}`, the task without its description |
| `call.consent_changed` | `{id, call, user, name, external, answer}`: `answer` is `accepted` or `refused`, `external` tells a guest                                                                                   |
| `call.bot_removed`     | `{id, call, reason}`: `removed`, `left` (the bot left by itself: not sent back to its integration), `expired` (it did not join in time) or `integration_off`                                |
| `call.ended`           | `{id, call, duration_s, reason}`, `reason` being why the [call ended](../chats/README.md#calls)                                                                                             |

#### Mention

`bot.mentioned` is how people ask a bot something: "@gitlab link this merge request". It comes when a message, a comment on a task or a comment on a page mentions the bot by its id (the composer's `<@user id>` in a message, a member mention node in a comment), and when an edit adds such a mention (one already there asks nothing again). `@channel`, `@here` and group mentions never reach a bot, nor do encrypted messages, nor the bot's own content, nor what another bot wrote: a bot never asks a bot, so that one integration cannot drive another with its scopes, and two cannot answer each other forever. In a direct chat with the bot (the one direct chat that is not encrypted, opened by a person), every message of the person asks the bot, mentioned or not; `mentions` then holds only the members actually mentioned. The bot must see where it is mentioned, with the area's read scope: a chat it is a member of (`chats:read`; a bot not in the chat is not mentioned at all, its mention staying plain text, as anyone's), a task of a project it sees (`tasks:read`), a page it may view (`pages:read`). The `actor` is the author.

```json
{
  "where": "message",
  "text": "<@0193b8c4-0000-7000-8000-000000000001> link this merge request",
  "mentions": ["0193b8c4-0000-7000-8000-000000000001"],
  "author": "<user id>",
  "chat": "<chat id>",
  "thread_root": "<the thread to answer in>",
  "message": { ...Message }
}
```

| Field         | Where          | Description                                                                                                                |
|---------------|----------------|----------------------------------------------------------------------------------------------------------------------------|
| `where`       | all            | `message`, `task_comment` or `page_comment`                                                                                |
| `text`        | all            | The content in Markdown, member mentions written `<@user id>` (a message's body as is; a comment rendered from its blocks) |
| `mentions`    | all            | The members it mentions (groups left out), the bot among them                                                              |
| `author`      | all            | Who wrote it; `null` once their account is gone                                                                            |
| `chat`        | `message`      | The chat                                                                                                                   |
| `thread_root` | `message`      | Where to answer: the message's thread root for a reply, else the message itself (post with it as `thread_root`)            |
| `message`     | `message`      | The [Message](#message)                                                                                                    |
| `project`     | `task_comment` | The task's project                                                                                                         |
| `task`        | `task_comment` | The [Task](#task)                                                                                                          |
| `page`        | `page_comment` | The [Page](#page)                                                                                                          |
| `thread`      | comments       | The comment thread, to reply in                                                                                            |
| `comment`     | comments       | The comment                                                                                                                |

#### Installation

`{id, bot, scopes, events}`: the scopes and events the integration now holds.

## Webhooks

An integration whose manifest names a `webhook_url` gets each event as a delivery, which the worker POSTs there with the payload as body:

| Header                      | Value                                                                                              |
|-----------------------------|----------------------------------------------------------------------------------------------------|
| `Content-Type`              | `application/json`                                                                                 |
| `User-Agent`                | `BusyPeople-Webhooks/1`                                                                            |
| `X-BusyPeople-Event`        | The event type, e.g. `task.updated`                                                                |
| `X-BusyPeople-Event-Id`     | The event's id: the same on each attempt, to drop duplicates                                       |
| `X-BusyPeople-Installation` | The integration's id                                                                               |
| `X-BusyPeople-Timestamp`    | When it was signed, in Unix seconds                                                                |
| `X-BusyPeople-Signature`    | `v1=` and the hex HMAC-SHA256 of `<timestamp>.<body>`, keyed with the integration's signing secret |

To check a webhook, an integration computes `HMAC-SHA256(signing_secret, timestamp + "." + raw_body)`, compares its hex with the signature in constant time, and should refuse a timestamp more than 5 minutes off. The SDK's `VerifySignature` does, and a test vector shared by `SignWebhook`'s test and the SDK's keeps both sides signing alike. Header names are case-insensitive (Go sends them as `X-Busypeople-...`).

An attempt succeeds on a `2xx` answer within 10 s (`WebhookTimeout`). Redirects are not followed, the answer is read up to 64 KiB, and only https URLs are posted to, on public addresses only unless the instance setting `integrations.allow_private_webhooks` is on (checked on the address dialed, after name resolution); with `integrations.allow_local`, http URLs on any address too.

### Retries and pause

- A failed attempt is tried again after 30 s, doubling with each failure up to an hour, give or take 20% (`RetryDelay`), for 24 h (`RetryWindow`): past it, the delivery is dropped (`expired`).
- A webhook failing for 24 h (`PauseAfter`) is paused: its deliveries wait, its admins get the `integration.webhooks_paused` notification, and the integration's admins get an `IntegrationChanged` message (state `webhooks_paused` in the REST API). Every 15 minutes (`ProbeInterval`), the worker sends a paused webhook its oldest delivery waiting: an answer resumes it. An admin resumes it at once with `ResumeWebhooks`. Either way, its deliveries waiting are due again at once.
- While integrations are off in the workspace or the integration is not set up (its secret rotated), its deliveries wait without an attempt, then expire after 24 h.
- Past the workspace's `integrations.webhook_backlog`, the oldest deliveries waiting are dropped (`backlog`): `Webhooks` counts them, and the metrics too.
- A removed integration's deliveries waiting are dropped (`removed`) but `installation.deleted`, which is attempted once. A manifest that no longer names a webhook drops them too (`no_webhook`).

### Worker

The delivery worker of each server claims the deliveries due every second, or as soon as events are stored: at most 16 sends at once per server and 2 per integration (an integration being sent to is left out of the next claim, so a slow one does not hold the others up). A claim moves the deliveries' next attempt a lease ahead (`FOR UPDATE SKIP LOCKED`), so several servers share the work and a delivery a stopped server held comes back after the lease (70 s). Each attempt is recorded in `integrations_deliveries` (state, attempts, last status and error), which `Deliveries` pages, newest first; a webhook's health (failing since, paused at, next probe) is in `integrations_webhooks`, and `Webhooks` reads it with the counts of deliveries waiting and dropped from the backlog. `DeliverOnce` runs a round and waits for it.

## WebSocket

An integration also receives its events live on the [realtime WebSocket](../realtime/README.md#integration-sockets), with or without a webhook: the socket is one more channel, never a replacement, and webhooks go on as above. An integration without a `webhook_url` gets no delivery, but its events are stored all the same, for its sockets to catch up on.

1. With its access token, it asks `POST /realtime/tickets` (open to any integration, one API call) for a single-use ticket, valid 30 s.
2. It opens `GET /realtime?ticket=<ticket>` (from any origin), adding `&last_event_id=<id>` to catch up from the last event it got, by webhook or socket.
3. It reads `integration.event` frames, whose `data` is the event as its webhook body; `integration.gap` when the last event id is no longer stored (past the 7 days of retention) or unknown; `integration.ready` once the catch-up is over.

At most 5 sockets per integration are open at once (`4429` past it). Its sockets close when it is removed or its secret changes (`4401`, after the events stored before, `installation.deleted` included), and when integrations go off for its workspace (`4403`): `CheckSocket` tells realtime, which asks it every minute and at once on each `IntegrationChanged`. A socket stays open past the expiry of the token that opened it. The integration needs no scope for the socket: it carries the events the integration already receives.

## Metrics

Declared in [metrics.go](metrics.go).

| Metric                                        | Type      | Labels             | Description                                                        |
|-----------------------------------------------|-----------|--------------------|--------------------------------------------------------------------|
| `bp_integrations_events_stored_total`         | counter   | `event`            | Events stored for integrations                                     |
| `bp_integrations_deliveries_total`            | counter   | `outcome`, `event` | Webhook attempts: `delivered`, `failed` or `dropped`               |
| `bp_integrations_deliveries_duration_seconds` | histogram | `outcome`          | Time a webhook attempt takes                                       |
| `bp_integrations_deliveries_dropped_total`    | counter   | `reason`           | Deliveries given up: `backlog`, `expired`, `removed`, `no_webhook` |
| `bp_integrations_webhooks_paused_total`       | counter   |                    | Webhooks paused after a day of failures                            |
| `bp_integrations_webhooks_resumed_total`      | counter   | `by`               | Webhooks resumed, by an `admin` or a `probe`                       |

## Settings

| Instance setting (`integrations`)     | Default | Description                                                                                                                                    |
|---------------------------------------|---------|------------------------------------------------------------------------------------------------------------------------------------------------|
| `integrations.enabled`                | off     | The instance switch                                                                                                                            |
| `integrations.allow_private_webhooks` | off     | Lets webhooks reach private, loopback and link-local addresses (integrations run in-network)                                                   |
| `integrations.allow_local`            | off     | Development only: manifests, logos, setup pages and webhooks may be plain http, on any address (see [Local integrations](#local-integrations)) |

### Local integrations

Someone developing an integration runs it on their machine, next to a development server: `integrations.allow_local` lets that server take it. Its manifest URL and the manifest's URLs may then be `http`, and the manifest, logo, webhooks and setups [without a browser](#without-a-browser) reach any address, loopback and private ones included (`ManifestFetcher` uses [`oauth.NewLocalHTTPFetcher`](../oauth/README.md#clients); webhooks go out with `ReachLocal`). Nothing else changes: the setup, tokens and events work as in production. The setting is read at each fetch and delivery. Never turn it on for an instance others use: any workspace admin could make the server call its own network. Integrations added meanwhile keep their http URLs once it is off: their manifest refresh then fails (a warning), and their webhooks too.

## Events to the web app

Each change publishes an `IntegrationChanged` [broker](../broker/README.md) message to the workspace's admins, which [realtime](../realtime/README.md) sends as `workspace.integration.updated` or `workspace.integration.deleted` frames carrying the integration's id: a webhook paused or resumed too. Admin actions are written to the [admin logs](../adminlogs/README.md) (subject `integration`), a webhook resumed included. Each change also drops the cached answer of [`integrationevents`](../integrationevents/README.md) telling whether the workspace has integrations.

## Dependencies

| Dependency                                            | Description                                                                                                                                                  |
|-------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md)                 | Logs of the admins' actions                                                                                                                                  |
| [`Broker`](../broker/README.md)                       | `IntegrationChanged` and `IntegrationEventStored` messages; the `IntegrationSource` handler                                                                  |
| [`Notifications`](../notifications/README.md)         | Updates waiting, manifest warnings and webhooks paused, to the admins                                                                                        |
| [`Plans`](../plans/README.md)                         | The `integrations` feature and limits                                                                                                                        |
| [`Realtime`](../realtime/README.md)                   | Checks the integrations' sockets with `CheckSocket` (`SetIntegrationChecker`)                                                                                |
| [`Settings`](../settings/README.md)                   | The instance switch, the call history's retention, private webhooks                                                                                          |
| [`Users`](../users/README.md)                         | Bot users                                                                                                                                                    |
| [`Workspaces`](../workspaces/README.md)               | Bot membership, names, links; the admins opening settings                                                                                                    |
| [`WorkspaceSettings`](../workspacesettings/README.md) | The workspace switch and limits; the language of the admins opening settings                                                                                 |
| [`WorkHours`](../workhours/README.md)                 | The time zone of the admins opening settings                                                                                                                 |
| `Pages`                                               | Pages as a bot sees them, and the folder of an integration that writes pages, kept in sync at each change of it ([botviews](botviews/README.md))             |
| `CalendarEvents`                                      | Calendar events as a bot sees them ([botviews](botviews/README.md))                                                                                          |
| `Fetcher`                                             | Manifests and logos (`oauth.HTTPFetcher`)                                                                                                                    |
| `WebhookSender`                                       | Posts the webhooks and the setups [without a browser](#without-a-browser) (`HTTPWebhookSender`)                                                               |
| `settings.SensitiveKey`                               | Derives the signing secrets, and the client secrets of the setups without a browser                                                                          |
| `PublicURL`                                           | `REST_PUBLIC_URL` without its trailing slash, for the API and token URLs (provided by the [integrations resource](../rest/resources/integrations/README.md)) |
| [`cachestore.Storer`](../cachestore/README.md)        | Setup and settings codes, call counts; whether a workspace has integrations                                                                                  |
| [`db.Handler`](../db/README.md)                       | Integrations, their tokens, calls, events and deliveries                                                                                                     |
| `*zap.Logger`                                         | Structured logging                                                                                                                                           |
