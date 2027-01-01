# integration

The Go SDK of BusyPeople [integrations](../../internal/pkg/integrations/README.md): services run outside BusyPeople that join workspaces as bots. It is a Go module of its own, `busypeople.tech/server/pkg/integration`, versioned with the server: each release `vX.Y.Z` of the server is also tagged `pkg/integration/vX.Y.Z`. Importing it compiles none of the server's dependencies, only the standard library and `github.com/gorilla/websocket`. A bot that takes part in [calls](#calls) imports `pkg/integration/call`, which compiles a WebRTC library ([pion](https://github.com/pion/webrtc)) too.

```sh
go get busypeople.tech/server/pkg/integration
```

| Part                  | Does                                                                                                                   |
|-----------------------|------------------------------------------------------------------------------------------------------------------------|
| [Bot](#a-bot)         | An `http.Handler` serving the manifest, the setup page and the webhook; dispatches the events to its handlers          |
| [Setup](#setup)       | Exchanges the setup code for the installation's credentials, keeps them in a `Store`, sends the admin back             |
| [Settings](#settings) | Tells which workspace admin opens the integration's own settings page                                                  |
| [Tokens](#tokens)     | Gets the access tokens (OAuth `client_credentials`), renews them before they expire and once when refused              |
| [REST](#rest-client)  | `Client.Do` for any route open to integrations, typed calls for the common ones, typed errors                          |
| [Webhooks](#webhooks) | Checks the signature and the timestamp, runs the handlers then answers, drops duplicates                               |
| [Stream](#websocket)  | The realtime WebSocket per installation: tickets, pings, reconnection with backoff, catch-up from the last event, gaps |
| [Mentions](#mentions) | `bot.mentioned` with its author read, the request without the bot's own mention, and a reply in the right place        |
| [Actions](#actions)   | Buttons under the bot's messages: open something, or tell the bot who clicked                                          |
| [Pages](#pages)       | The integration's folder, pages and who reads them, and pages written live                                             |
| [Calls](#calls)       | Package `call`: joins the calls the bot is invited to, and gives the audio of each person who accepts                  |
| [Fake server](#tests) | `integrationtest`: the server's endpoints in memory, to test an integration without a server                           |

## A bot

The smallest integration answers "Hello, <name>!" when someone mentions it ([examples/hello](examples/hello/main.go)):

```go
manifest := integration.Manifest{
	Name:        "Hello",
	Description: map[string]string{"en_US": "Answers \"Hello, <name>!\" when mentioned"},
	HomepageURL: "https://hello.example.com",
	TermsURL:    "https://hello.example.com/terms",
	PrivacyURL:  "https://hello.example.com/privacy",
	Publisher:   integration.Publisher{Name: "Hello Inc", Email: "dev@hello.example.com"},
	Support:     integration.Support{Email: "help@hello.example.com"},
	BaseURL:     "https://hello.example.com",
	Scopes:      []integration.Scope{integration.ChatsRead, integration.ChatsWrite},
}
if err := manifest.Validate(); err != nil {
	log.Fatal(err)
}
bot := integration.New(manifest, integration.FileStore("installations.json"))

bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
	return m.Reply(ctx, "Hello, "+m.Author.Name+"!")
})

log.Fatal(http.ListenAndServe(":8080", bot))
```

The bot serves these paths under `BaseURL` (which may have a path of its own):

| Path             | Serves                                                                                                                                           |
|------------------|--------------------------------------------------------------------------------------------------------------------------------------------------|
| `/manifest.json` | The manifest: `Manifest`'s fields, `setup_url`, `settings_url` (with `WithSettings`), `webhook_url` (webhook delivery), and the handlers' events |
| `/setup`         | The `setup_url`: exchanges the code, saves the credentials in the store, sends the admin back                                                    |
| `/settings`      | The `settings_url`, with `WithSettings` only: exchanges the code, then calls your function with the admin                                        |
| `/events`        | The `webhook_url`, with webhook delivery only: checks the signature and calls the handlers                                                       |

### The manifest

The server refuses a manifest without the fields it requires: `Validate` tells which are missing, before an admin tries to add the bot. It does not check their form, which the server checks when it reads the manifest (https URLs, lengths, SPDX expression, country codes).

| Field                                   | Required         | What                                                                                                                  |
|-----------------------------------------|------------------|-----------------------------------------------------------------------------------------------------------------------|
| `Name`                                  | yes              | The bot's display name (64 characters), its mention handle derived from it                                            |
| `Description`                           | yes              | What it does, per locale code (`en_US`, `fr_FR`): `en_US` required, 500 characters each. Unknown locales are ignored  |
| `Summary`                               | no               | A one-line tagline per locale, `en_US` required when given, 120 characters each                                       |
| `HomepageURL`, `TermsURL`, `PrivacyURL` | yes              | Its site, terms of service and privacy policy                                                                         |
| `Publisher`                             | yes              | `Name` and `Email` (how the workspace admins reach you), and an optional `URL`                                        |
| `Support`                               | yes              | Where its users get help: `URL`, `Email` or both                                                                      |
| `License`                               | no               | An SPDX license expression (`MIT`, `MIT OR Apache-2.0`); empty when not open source                                   |
| `SourceURL`                             | with a `License` | Its source code                                                                                                       |
| `DocumentationURL`, `ChangelogURL`      | no               | How to use it, and its changes                                                                                        |
| `Categories`                            | no               | 3 at most, among the `Category...` constants                                                                          |
| `Screenshots`                           | no               | 5 at most: a `URL` and a `Caption` per locale                                                                         |
| `Pricing`                               | no               | `PricingFree`, `PricingFreemium` or `PricingPaid`                                                                     |
| `DirectChats`                           | no               | `DirectChatsReadOnly` for a bot that only sends messages: people cannot write to it in their direct chat, nor call it |
| `DataLocations`                         | no               | The countries it keeps its data in, ISO 3166-1 alpha-2 codes (`FR`, `US`)                                             |
| `LogoURL`                               | no               | The bot's picture: PNG, JPEG, WebP, GIF or ICO (not SVG), 256 KiB and 4 megapixels at most, else ignored              |
| `BaseURL`, `Scopes`                     | yes              | Where the bot is reached, and what it may read and write                                                              |

When a new manifest changes `TermsURL`, `PrivacyURL`, `License` or `Publisher`, the server tells the workspace admins.

`ManifestHandler`, `SetupHandler`, `SettingsHandler` and `WebhookHandler` give each alone, to mount them in another router. To try it, run it behind https, then a workspace admin adds `https://hello.example.com/manifest.json` and anyone writes "@hello" in a channel the bot was added to.

### The same bot over the WebSocket

With `Delivery: integration.WebSocket`, the manifest names no `webhook_url`, so the server sends no webhooks: `Stream` opens the connections itself, and nothing but the manifest and the setup page has to be reachable ([examples/hello-ws](examples/hello-ws/main.go)). The handlers do not change.

```go
manifest.Delivery = integration.WebSocket
bot := integration.New(manifest, integration.FileStore("installations.json"))

bot.OnMention(func(ctx context.Context, m *integration.Mention) error {
	return m.Reply(ctx, "Hello, "+m.Author.Name+"!")
})

// Serves /manifest.json and /setup only.
go func() { log.Fatal(http.ListenAndServe(":8080", bot)) }()

// One socket per installation, new ones included.
log.Fatal(bot.Stream(context.Background()))
```

## Setup

1. A workspace admin adds the manifest's URL; the server sends their browser to `setup_url` with `code` (single use, 5 minutes), `installation`, `api_url` and `return_url`.
2. The setup page checks `api_url` (`WithAPIURLCheck`; by default https, or http on a loopback address), then posts the code to `<api_url>/integrations/exchange` (`Exchange`, also usable alone).
3. The answer is the `Installation`: its id (the OAuth `client_id`), `client_secret`, `signing_secret`, `token_url`, `api_url`, workspace, bot, scopes and events. It is refused when it names another installation than the one asked, another API, or a token URL outside the API; and when the store already holds that installation id for another API (`ErrOtherServer`), so a forged setup cannot replace a real installation's credentials.
4. The store saves it, `WithOnInstall` runs, the stream opens its socket, and the browser goes back to `return_url`.

The server may also run the setup without a browser, for a workspace that a SaaS manages: it posts `code`, `installation`, `api_url` and `return_url` to the `setup_url`, as a JSON object (16 KiB at most). The checks are the same. The answer is `204` once the credentials are saved and `WithOnInstall` ran, else the status of the failure with a short message, never a redirect. Anything but `204` is a failed setup for the server, which drops the credentials it gave: it runs the setup again later. A setup page of your own must accept both.

A rotated secret runs the same flow again: the new credentials replace the old ones. The setup page is public: an integration serving known servers only should restrict `WithAPIURLCheck` to them. One that anyone may add from a server of their own should [check the addresses](#addresses) it connects to.

### Addresses

The server chooses where the SDK connects: its API's URL, its redirects, its media server. An integration open to servers it does not know refuses the addresses of its own network, or a malicious server could reach them through it:

```go
bot := integration.New(manifest, store, integration.WithAddressCheck(integration.PublicAddress))
```

`WithAddressCheck` takes any `func(netip.Addr) error`; an error refuses the address, and nothing is sent to it. Without the option, every address is accepted: a server on a private network works.

| Connection                               | What is checked                                                                                                  |
|------------------------------------------|------------------------------------------------------------------------------------------------------------------|
| Setup and settings, tokens, REST API     | Each address connected to, redirects included                                                                    |
| Realtime WebSocket, media server's       | Each address connected to                                                                                        |
| STUN and TURN servers (UDP, TCP and TLS) | The address their name resolves to                                                                               |
| Audio of a call                          | Each address the media server gives, or sends from. Names in `.local` are ignored: finding them asks the network |

- **The check gets the address, never the name**, once resolved and right before the connection: a name cannot lead to a refused address. IPv4-mapped addresses come as IPv4, and without a zone.
- **`PublicAddress`** refuses private, loopback, link-local, shared (`100.64.0.0/10`), multicast, documentation and reserved addresses, and the IPv6 ranges that embed an IPv4 one (IPv4-mapped, NAT64, 6to4, Teredo). On a network that reaches IPv4 only through NAT64, it refuses every IPv4 server.
- **No proxy is used** with a check, neither the environment's (`HTTPS_PROXY`) nor the HTTP client's: a proxy resolves the names itself, so the check would only see the proxy. Where a proxy is the only way out, leave the option out and have the proxy refuse the addresses.
- **With `WithHTTPClient`**, the SDK uses a copy of the client: its timeout, TLS configuration and other settings are kept, but not its proxy nor its dialer (`DialContext`, `DialTLSContext`). When its `Transport` is not an `*http.Transport`, nothing can be checked, so every call is refused.
- **Errors match `ErrAddressRefused`**, and the check's own error. The realtime WebSocket tries again, less and less often, up to every 10 minutes. A call ends: see [below](#what-the-package-does-by-itself).
- `Client.AddressCheck()` and `Client.HTTPClient()` give the check and the checked client, for the connections your code makes to the server.

### Stores

| Store              | Keeps                                                                                                    |
|--------------------|----------------------------------------------------------------------------------------------------------|
| `NewMemoryStore()` | Installations and last event ids in memory, lost at exit                                                 |
| `FileStore(path)`  | Installations and last event ids in a JSON file (mode `0600`, replaced atomically); not encrypted        |
| Yours              | Implement `Store` (`Save`, `Get`, `Delete`, `List`), and `CursorStore` to resume streams after a restart |

The credentials let anyone act as the bot: a store writing them anywhere should encrypt them.

## Settings

With `WithSettings`, workspace admins open your settings page from the integration's page in BusyPeople, and you know who they are without a sign-in of your own:

```go
bot := integration.New(manifest, store, integration.WithSettings(
	func(w http.ResponseWriter, r *http.Request, s integration.Settings) {
		openSession(w, s.Installation.ID, s.Admin.UserID, s.ReturnURL) // A session of yours, in a cookie.
		http.Redirect(w, r, "/preferences", http.StatusSeeOther)
	}))
```

1. The manifest gets a `settings_url`: `BaseURL` and `SettingsPath`. The server sends the admin's browser there with `code` (single use, 5 minutes), `installation`, `api_url` and `return_url`.
2. The page finds the installation in the store, refuses an `api_url` other than the stored one, and exchanges the code with the installation's access token (`Client.ExchangeSettings`, also usable alone): the token only ever goes to the stored API URL.
3. Your function gets `Settings`: the `Installation`, the `Admin` (`UserID`, `Name`, `EffectiveLocale`, `EffectiveTimeZone`) and the `ReturnURL`, back to the integration's page, which the server gives with the exchange.

The code works once, so answer with a redirect to a page of your own: reloading the first one fails. Check in your session which installation it is for: an admin of one workspace is not one of the others. They were an admin when they opened the page: keep the session short. A code that is invalid, expired, used or of another installation is `ErrInvalidSettingsCode`; the page then tells the admin to open the settings from BusyPeople again. Its answers carry `Cache-Control: no-store` and `Referrer-Policy: no-referrer`, and the SDK never logs the code: keep the query out of your access logs too.

## Tokens

Each `Client` gets its access tokens from the installation's `token_url` (`grant_type=client_credentials`, the id and secret in HTTP Basic), keeps the current one, and asks for a new one 5 minutes before it expires (tokens last an hour). Concurrent calls share one request. A call answered `401` renews the token and is made once more.

| Token endpoint answer     | Error                                     | Means                                         |
|---------------------------|-------------------------------------------|-----------------------------------------------|
| `401 invalid_client`      | `*TokenError` matching `ErrInvalidClient` | Removed, or secret rotated: stop until set up |
| `400 unauthorized_client` | `*TokenError` matching `ErrUnavailable`   | Integrations are off: try again later         |

## REST client

`bot.Client(ctx, installation)`, or `e.Client()` in a handler, calls the API as the installation's bot. `Do(ctx, method, path, in, out)` calls any route open to integrations (the server's OpenAPI spec gives each one's `x-integration-scope`), with `in` as the JSON body and the answer decoded into `out`. The typed calls cover the common ones:

| Method                                          | Route                                                                                              | Scope                        |
|-------------------------------------------------|----------------------------------------------------------------------------------------------------|------------------------------|
| `PostMessage`                                   | `POST /chats/{id}/messages` (makes the message's UUIDv7 id when empty)                             | `chats:write`                |
| `EditMessage`                                   | `PATCH /chats/{id}/messages/{message}` (the text, the [actions](#actions), the [files](#files))    | `chats:write`                |
| `UploadFile`                                    | `POST /files`, `PUT /files/{id}/content` (see [Files](#files)). Needs `chats:write` too for a chat | `files:write`                |
| `DeleteFile`                                    | `DELETE /files/{id}` (the bot's)                                                                   | `files:write`                |
| `OpenDirectChat`                                | `POST /chats/direct` (creates the chat the first time)                                             | `chats:write`                |
| `OpenTopic`                                     | `POST /chats/topics` (a task's chat, created the first time). Needs `tasks:read` too               | `chats:write`                |
| `CommentTask`                                   | `POST /projects/{id}/tasks/{task}/threads[/{thread}/comments]`                                     | `tasks:write`                |
| `CommentPage`                                   | `POST /documents/{id}/threads[/{thread}/comments]`                                                 | `pages:write`                |
| `CreateTaskComment`, `CreatePageComment`        | The same routes, with images. These need `files:read` too                                          | `tasks:write`, `pages:write` |
| `EditTaskComment`, `EditPageComment`            | `PATCH .../comments/{comment}` (the bot's)                                                         | `tasks:write`, `pages:write` |
| `DeleteTaskComment`, `DeletePageComment`        | `DELETE .../comments/{comment}` (the bot's)                                                        | `tasks:write`, `pages:write` |
| `IntegrationFolder`                             | `GET /documents/integration-folder`                                                                | `pages:read`                 |
| `CreateFolder`, `CreatePage`                    | `POST /documents/folders`, `POST /documents`                                                       | `pages:write`                |
| `PageAccess`, `SetPageAccess`                   | `GET`, `PUT /documents/{id}/access`                                                                | `pages:write`                |
| `FolderAccess`, `SetFolderAccess`               | `GET`, `PUT /documents/folders/{id}/access`                                                        | `pages:write`                |
| `LatestPageVersion`                             | `GET /documents/{id}/versions` (the first one)                                                     | `pages:read`                 |
| `SavePageLive`, `SavePage`                      | `PUT /documents/{id}/live`, `POST /documents/{id}/versions` (see [Pages](#pages))                  | `pages:write`                |
| `ListCalls`, `GetCall`, `JoinCall`, `LeaveCall` | `GET /calls/bots`, `GET /calls/bots/{id}`, `POST .../join`, `POST .../leave` (see [Calls](#calls)) | `calls:read`                 |
| `RefuseCall`                                    | `POST /calls/bots/{id}/refuse` (tells who invited the bot, with a reason)                          | `calls:read`                 |
| `GetTask`, `GetTaskByNumber`                    | `GET /projects/{id}/tasks/{task}`, `GET /projects/tasks/by_number/{number}`                        | `tasks:read`                 |
| `ListTasks`                                     | `GET /projects/{id}/tasks` (filters, order, `Range`)                                               | `tasks:read`                 |
| `CreateTask`, `UpdateTask`                      | `POST /projects/{id}/tasks`, `PATCH /projects/{id}/tasks/{task}`                                   | `tasks:write`                |
| `CompleteTask`, `CloseTask`, `ReopenTask`       | `PUT /projects/{id}/tasks/{task}/completed`, `PUT .../closed`                                      | `tasks:write`                |
| `ArchiveTask`, `UnarchiveTask`                  | `PUT /projects/{id}/tasks/{task}/archived`                                                         | `tasks:write`                |
| `MoveTask`                                      | `PUT /projects/{id}/tasks/{task}/position` (the order, the status, the parent)                     | `tasks:write`                |
| `ListProjects`                                  | `GET /projects/my` (the bot's)                                                                     | `tasks:read`                 |
| `ListTaskStatuses`, `ListTaskLabels`            | `GET /projects/{id}/task-statuses`, `GET /projects/{id}/labels`                                    | `tasks:read`                 |
| `ListMilestones`                                | `GET /projects/{id}/milestones`                                                                    | `tasks:read`                 |
| `GetMember`                                     | `GET /workspaces/members/{user}`                                                                   | none                         |
| `GetMembers`                                    | `GET /workspaces/members_batch` (50 at most)                                                       | none                         |
| `ListMembers`                                   | `GET /workspaces/members` (`text`, `kind`, `Range`)                                                | none                         |
| `Me`                                            | The bot's own member                                                                               | none                         |
| `ExchangeSettings`                              | `POST /integrations/settings/exchange` (see [Settings](#settings))                                 | none                         |
| `RealtimeTicket`                                | `POST /realtime/tickets`                                                                           | none                         |

A `Member` tells how to write to them, without any scope: `EffectiveLocale` is their language (`fr_FR`), else the workspace's default, else `en_US`; `EffectiveTimeZone` is the time zone of their profile (`Europe/Paris`), else the workspace's, else `UTC`. `TimeZone` is their profile's alone, `nil` when they never set one. Both effective fields are empty from a server too old to send them: write in English then, with `TimeZone`, else UTC.

A bot creates and changes tasks in the projects it is a member of (`ListProjects`):

```go
task, err := c.CreateTask(ctx, project, integration.NewTask{
	Name: "Ship it", Description: "What is **left**", Labels: []string{"priority::high"},
})
// Only what is given changes; an empty id, a zero date or an empty slice removes.
task, err = c.UpdateTask(ctx, project, task.ID, integration.TaskEdit{Assignee: &alice, DueDate: &time.Time{}})
task, err = c.CompleteTask(ctx, project, task.ID, false) // Without its sub-tasks.
```

- **Retries:** calling `CreateTask` again creates another task. After an error that is not an `*APIError`, such as a timeout, the task may exist.
- **Description:** it is a document of its own. Change it with `SavePage` on the task's `DescriptionDocument`, with `pages:write`.
- **Deleting:** integrations cannot delete tasks: archive them.
- **Events:** the tasks they carry have no `DescriptionDocument` nor `Labels`: read them with `GetTask`.

Comments are ProseMirror documents: `CommentDoc` makes one from plain text (paragraphs, line breaks, `<@user id>` mentions), as `CommentTask` and `CommentPage` do; `CreateTaskComment` and `CreatePageComment` add [images](#in-a-comment). Messages take Markdown.

An error answer is an `*APIError` (`Status`, `Type`, `Message`, `Details`, `Fields`, `Data`, `RetryAfter`), matching with `errors.Is`:

| Answer                     | Matches                | Notes                                                                                           |
|----------------------------|------------------------|-------------------------------------------------------------------------------------------------|
| `403 IntegrationScope`     | `ErrScope`             | `MissingScope()` names the scope; none for a route closed to integrations                       |
| `403 IntegrationsOff`      | `ErrUnavailable`       | A switch is off (instance, plan or workspace): nothing is lost meanwhile                        |
| `429 RateLimit`            | `ErrRateLimited`       | `RetryAfter`; `WithRateLimitRetries(n, maxWait)` waits and tries again                          |
| `401 BadAuthentication`    | `ErrUnauthorized`      | After the renewed token was refused too                                                         |
| `404`                      | `ErrNotFound`          | Nothing there, or nothing the bot sees                                                          |
| `501 NoRealtime`           | `ErrNoRealtime`        | The server has no WebSocket (no cache store)                                                    |
| `409 PageChanged`          | `ErrPageChanged`       | Someone saved another version of the page since                                                 |
| `409 PageLiveEdited`       | `ErrPageLiveEdited`    | Members edit the page, or another integration writes it live                                    |
| `410 BotInvitationExpired` | `ErrInvitationExpired` | The bot joined a call over 1 minute after its invitation                                        |
| `413 PayloadTooLarge`      | `ErrFileTooLarge`      | The file is larger than the server takes                                                        |
| `403 PlanQuota`            | `ErrQuota`             | For a file, the workspace's storage is full                                                     |
| `415 UnsupportedMediaType` | `ErrFileType`          | The server refuses this media type, or the content is something else                            |
| `503 NoStorage`            | `ErrNoStorage`         | The workspace has nowhere to store files                                                        |
| `422 InvalidRequest`       | `ErrInvalidFile`       | A file cannot be used there: `InvalidFiles()` names it. For messages, tasks, pages and comments |
| `422 InvalidRequest`       | `ErrTooManyFiles`      | More files than a message takes: `MaxFiles()`                                                   |

The typed subset is written by hand rather than generated from the OpenAPI spec: a generated client of every route open to integrations would bring a code generator's runtime and thousands of lines for routes most integrations never call, while `Do` reaches all of them.

## Webhooks

The server posts each event to `webhook_url`, signed with the installation's signing secret:

| Header                      | Value                                                 |
|-----------------------------|-------------------------------------------------------|
| `X-BusyPeople-Event`        | The event type                                        |
| `X-BusyPeople-Event-Id`     | The event id, the same on each attempt                |
| `X-BusyPeople-Installation` | The installation's id                                 |
| `X-BusyPeople-Timestamp`    | When it was signed, in Unix seconds                   |
| `X-BusyPeople-Signature`    | `v1=` and the hex HMAC-SHA256 of `<timestamp>.<body>` |

The webhook handler reads the signing secret of the installation named, checks the signature in constant time and the timestamp within 5 minutes (`VerifySignature`; `Sign` signs as the server does), and checks the event is that installation's. It runs the handlers, at most 16 events at a time (`WithWebhookConcurrency`, the others waiting), then answers `200`. A process that stops while handling an event never answered it, so the server delivers it again: no event is lost.

> **Handle a webhook event within 10 seconds.** The server waits 10 s for the answer, wait for a free slot included; past it, it counts the attempt as failed and delivers the event again later (from 30 s, doubling up to 1 hour, for 24 hours; after 24 hours of failures it pauses the webhook). Hand longer work over to a queue or a goroutine of yours and return. A handler finishing late still counts: the next attempt finds the event handled and answers `200` at once.

Handler errors go to `WithErrorHandler` (logged by default), and the webhook still answers `200`: a bad event would fail again. A handler that wants the event again later (a service of its own down) returns an error wrapping `ErrRetry`: the webhook answers `503` and the server delivers it again. Over the WebSocket, `ErrRetry` is only reported. The server delivers at least once: the `Deduper` (`WithDeduper`; by default the last 10,000 ids in memory) drops an event already handled, by webhook or socket; an event is remembered only once handled, so make handlers safe to run twice. A forged or replayed request answers `401`.

## WebSocket

`Stream` opens one socket per installation of the store, and one more for each installation set up while it runs; it returns when its context ends. Each socket:

1. gets a ticket (`POST /realtime/tickets`) with the installation's token;
2. opens `GET /realtime?ticket=...&last_event_id=<last event handled>`;
3. hands the `integration.event` frames to the handlers, in order, keeping each event's id as the last one once handled (in the store when it is a `CursorStore`, so a restart resumes within the server's 7 days of retention);
4. calls the `OnGap` handlers on `integration.gap`: the last id is no longer stored, events may be missing, read the state through the API; live events follow;
5. pings every 25 s and answers the server's pings; 60 s of silence closes it.

| Close                                       | The stream                                                                     |
|---------------------------------------------|--------------------------------------------------------------------------------|
| `4401` removed or secret rotated            | Gets a new token: `invalid_client` stops the socket until the setup runs again |
| `4403` integrations off, workspace deleted  | Tries again after 30 s, doubling up to 10 minutes                              |
| `4429` more than 5 sockets                  | Same as `4403`                                                                 |
| `1011` catch-up failed, `1001` server stops | Reconnects after 1 s, doubling up to 5 minutes, from the last event            |
| Connection lost                             | Same as `1001`                                                                 |

Delays vary by 20%, and start over once a socket stayed open a minute. `installation.deleted` (or the socket's `4401` and `invalid_client`) ends an installation's socket; the SDK deletes a deleted installation from the store after its handlers.

## Events

Each `On...` method adds its event to the manifest and receives it typed; `On(type, fn)` receives any event raw (`Event.Object`, `Event.Decode`), for types the SDK does not know yet. Every event has its `ID`, `Type`, `Time`, `Integration`, `Workspace`, `Actor` (`person` or `bot`, nil for the system), `Changes` and `Client()`. The objects are described in the [integrations README](../../internal/pkg/integrations/README.md#events).

| Event                                                   | Handler                                                                      | Typed as              | Object                                                                                     |
|---------------------------------------------------------|------------------------------------------------------------------------------|-----------------------|--------------------------------------------------------------------------------------------|
| `bot.mentioned`                                         | `OnMention`                                                                  | `Mention`             | See [Mentions](#mentions)                                                                  |
| `task.created`, `task.updated`, `task.assigned`         | `OnTaskCreated`, `OnTaskUpdated`, `OnTaskAssigned`                           | `TaskEvent`           | `Task`                                                                                     |
| `task.deleted`                                          | `OnTaskDeleted`                                                              | `TaskDeletedEvent`    | `TaskRef` (`id`, `project`)                                                                |
| `task.commented`                                        | `OnTaskCommented`                                                            | `TaskCommentedEvent`  | `Task`, `Thread`                                                                           |
| `message.created`, `message.updated`, `message.deleted` | `OnMessageCreated`, `OnMessageUpdated`, `OnMessageDeleted`                   | `MessageEvent`        | `Message`                                                                                  |
| `message.action`                                        | `OnMessageAction`                                                            | `MessageActionEvent`  | `Key`, `Chat`, `Message` ([Actions](#actions))                                             |
| `form.opened`, `form.submitted`                         | `OnForm`, by the key of the button                                           | `FormEvent`           | `Values`, `Button`, `Context`, `Key`... ([Forms](#forms))                                  |
| `chat.member_added`, `chat.member_removed`              | `OnChatMemberAdded`, `OnChatMemberRemoved`                                   | `ChatMembersEvent`    | `Chat`, `Users`                                                                            |
| `page.created`, `page.updated`                          | `OnPageCreated`, `OnPageUpdated`                                             | `PageEvent`           | `Page`                                                                                     |
| `page.commented`                                        | `OnPageCommented`                                                            | `PageCommentedEvent`  | `Page`, `Thread`, `Comment`                                                                |
| `page.approved`                                         | `OnPageApproved`                                                             | `PageApprovedEvent`   | `Page`, `Approval` (its `Guest`, and no `Actor`, when approved from outside the workspace) |
| `event.created`, `event.updated`, `event.invited`       | `OnCalendarEventCreated`, `OnCalendarEventUpdated`, `OnCalendarEventInvited` | `CalendarEventEvent`  | `CalendarEvent`                                                                            |
| `file.created`, `file.deleted`                          | `OnFileCreated`, `OnFileDeleted`                                             | `FileEvent`           | `File`                                                                                     |
| `call.invited`                                          | `OnCallInvited`                                                              | `CallInvitedEvent`    | `CallInfo` (its task without the description)                                              |
| `call.consent_changed`                                  | `OnCallConsentChanged`                                                       | `CallConsentEvent`    | `ID`, `Call`, `Participant` (who, and their `Answer`)                                      |
| `call.bot_removed`                                      | `OnCallBotRemoved`                                                           | `CallBotRemovedEvent` | `ID`, `Call`, `Reason`                                                                     |
| `call.ended`                                            | `OnCallEnded`                                                                | `CallEndedEvent`      | `ID`, `Call`, `Duration`, `Reason`                                                         |
| `installation.updated`, `installation.deleted`          | `OnInstallationUpdated`, `OnInstallationDeleted`                             | `InstallationEvent`   | `InstallationObject` (scopes, events)                                                      |

The SDK keeps an `installation.updated`'s scopes and events in the store, and deletes the installation on `installation.deleted`, after the handlers.

## Mentions

`OnMention` receives `bot.mentioned` as a `Mention`: `Where` (`message`, `task_comment` or `page_comment`), `Text` (Markdown, mentions written `<@user id>`), `Mentions`, and where it is (`Chat`, `ThreadRoot` and `Message`; `Project` and `Task`; `Page`; `Thread` and `Comment`). Its `Author` is read through the API before the handler runs (`Author.Name`: first and last names, else nickname); only its `UserID` is set when that failed, none when the author's account is gone.

- `Request()` is the text without the bot's own mentions: what is asked.
- `Reply(ctx, text)` answers where it was asked: a message in `ThreadRoot`'s thread, or a comment in the task's or page's thread.

## Actions

A message of the bot may have up to 5 buttons (`MaxActions`), in any chat it writes in:

```go
msg, err := client.PostMessage(ctx, chat, integration.NewMessage{
	Body: "The notes of the meeting are ready.",
	Actions: []integration.Action{
		{
			Name:   map[string]string{"en_US": "Open the notes", "fr_FR": "Ouvrir les notes"},
			Style:  integration.ActionPrimary,
			Target: integration.OpenPage(page.ID),
		},
		{
			Name:   map[string]string{"en_US": "Approve", "fr_FR": "Approuver"},
			Target: integration.Callback("approve"),
			Once:   true,
		},
	},
})

bot.OnMessageAction(func(ctx context.Context, e *integration.MessageActionEvent) error {
	_, err := e.Client().EditMessage(ctx, e.Chat, e.Message.ID, integration.MessageEdit{
		Body:    e.Message.Body + "\n\nApproved by <@" + e.Actor.ID + ">.",
		Actions: []integration.Action{}, // Empty: removes them. Nil keeps them.
	})
	return err
})
```

| Target                                                         | Does                                                                                                    |
|----------------------------------------------------------------|---------------------------------------------------------------------------------------------------------|
| `OpenPage`, `OpenTask`, `OpenChat`, `OpenEvent`, `OpenProject` | Opens the item, which the bot must see. It gives no access to it                                        |
| `OpenURL`                                                      | Opens an https address in a new tab                                                                     |
| `OpenSettings`, `OpenIntegration`                              | Opens the integration's own [settings](#settings), or its page in BusyPeople. Shown to admins only      |
| `OpenReminders`                                                | Opens the reader's reminders                                                                            |
| `Callback`                                                     | Tells the bot who clicked: `OnMessageAction` adds `message.action` to the manifest (needs `chats:read`) |
| `OpenForm`                                                     | Opens a [form](#forms) in BusyPeople                                                                    |

- `Name` is per locale, `en_US` required, 64 characters each: everyone sees theirs. `Style` is `ActionPrimary`, `ActionDanger`, `ActionInfo` or nothing. `Icon` is [optional](#icons).
- `Disabled` only shows the name, greyed out, without a target: see [below](#changing-the-buttons).
- `ExpiresAt` ends an action. `Once` lets a callback work for one person (a form, for the first who completes it): the server then shows who used it.
- The server refuses the message when an action is wrong or opens what the bot does not see: `APIError.Details` lists why.
- A server older than the actions posts the message without them: `len(msg.Actions()) == 0` tells it, to put a link in the text instead (`EditMessage`).

### Icons

A button may have an [icon of Lucide](https://lucide.dev/icons) beside its label, on the left unless told otherwise. The buttons of messages, disabled ones too, and the `submit` and `cancel` of forms take the same `Icon`:

```go
ask := integration.Action{
	Name:   map[string]string{"en_US": "Ask the assistant", "fr_FR": "Demander à l'assistant"},
	Icon:   &integration.Icon{Name: "bot"},
	Target: integration.Callback("ask"),
}
next := forms.Item{
	Type: forms.TypeSubmit, ID: "next", Label: forms.Text{"en_US": "Next", "fr_FR": "Suivant"},
	Icon: &forms.Icon{Name: "arrow-right", Position: forms.IconRight},
}
```

- **It only decorates:** the label must say everything. An app that does not know an icon shows the button without.
- **Only the shape of the name is checked:** lowercase letters, digits and dashes, 64 at most. Something else is refused, as any mistake in a button.
- **An older server** ignores the icons of messages' buttons, but refuses a form that has one: `PostMessage`, `EditMessage` and `AnswerForm` then send it again without, by themselves. `Client.Do` does not.
- In tests, `SetNoIcons(true)` makes the fake server such an older one.

### Changing the buttons

`EditMessage` changes the buttons of a message at any time, for everyone in the chat. To say that a form was filled in, put a disabled button in its place once the form is done:

```go
bot.OnForm("refuse", func(ctx context.Context, e *integration.FormEvent) error {
	refuse(e.Context, e.Actor.ID, e.Values.String("reason"))
	if err := e.Done(ctx, forms.Text{"en_US": "Refused"}); err != nil {
		return err
	}
	_, err := e.Client().EditMessage(ctx, e.Chat, e.Message, integration.MessageEdit{
		Actions: []integration.Action{{
			Name:     map[string]string{"en_US": "Form filled, thanks", "fr_FR": "Formulaire rempli, merci"},
			Disabled: true,
		}},
	})
	return err
})
```

- **`Actions` replaces them all:** give again those to keep. Nil keeps them as they are, an empty list removes them.
- **After the last step only:** once its button is gone, a form can no longer be submitted, by its person nor by the others who have it open. When each person must fill it in, leave the button.
- **`Once` may be enough:** the server disables the button and shows who used it, without an edit. It stays used when you give it again with the same key; give it another key to make it work again.
- **Only the text changes** with a `Body` and no `Actions`.
- A server older than `Disabled` refuses it (`APIError`, 422): remove the button instead. An older app does not show it.

### Dimmed messages

Once what a message asks for is done, dim it: it stays in place, greyed, so that what is left to do stands out in the chat. Say in the text who did it and when: the server and the apps add nothing.

```go
_, err := c.EditMessage(ctx, chat, message, integration.MessageEdit{
	Body:    "Request from Ana. Handled by Bob at 10:32",
	Dimmed:  new(true),
	Actions: []integration.Action{}, // Its buttons would keep working.
})
```

- **`Dimmed`** is nil to keep the message as it is, and `new(false)` to show it as usual again. `NewMessage` has it too, for a message that asks for nothing.
- Nobody is notified, and the members see it at once. Not in a poll.
- **An older server** ignores it (`msg.Dimmed()` tells), but refuses an edit of `Dimmed` alone: change the text with it. An older app shows the message as usual.

## Files

`UploadFile` registers a file and sends its content in one call, streamed from an `io.Reader`. The server checks the name, the media type, the size and the storage quota before any content is sent.

```go
report, err := os.Open("report.pdf")
// ...
info, err := report.Stat()
// ...
f, err := c.UploadFile(ctx, integration.NewFile{
	Name: "report.pdf", MimeType: "application/pdf", Size: info.Size(), Chat: chat,
}, report)
if errors.Is(err, integration.ErrScope) || errors.Is(err, integration.ErrFileTooLarge) ||
	errors.Is(err, integration.ErrQuota) || errors.Is(err, integration.ErrFileType) ||
	errors.Is(err, integration.ErrNoStorage) {
	// The server does not take it: name the file in the text instead.
}
```

- **Who reads it:** with `Chat`, those who read that chat. Without, it is a file of the workspace, for a description, a page or a comment: **every member can read it**, even when the project or the page is restricted.
- **After an error**, nothing is left: the file registered is deleted.
- **Time:** only `ctx` limits an upload, not the timeout of the HTTP client.
- **Again:** after a rate limit or an expired token, the content is sent again by itself when it is an `io.Seeker`.
- **Deleting:** files count in the workspace's storage. Delete those no longer used with `DeleteFile`. The server only deletes the ones uploaded for a chat that are in no message after 24 hours.

### In a message

```go
msg, err := c.PostMessage(ctx, chat, integration.NewMessage{Body: "The report", Files: []string{f.ID}})

// The new list replaces the files, in its order; nil keeps them, an empty list removes them.
msg, err = c.EditMessage(ctx, chat, msg.ID, integration.MessageEdit{Files: []string{second.ID, f.ID}})
msg, err = c.EditMessage(ctx, chat, msg.ID, integration.MessageEdit{Body: "No report today", Files: []string{}})
err = c.DeleteFile(ctx, f.ID) // Once no message shows it.
```

- **Which files:** those the bot uploaded for this chat, in no other message. `ErrInvalidFile` tells another was given, and `APIError.InvalidFiles()` which ones.
- **How many:** `ErrTooManyFiles` tells there are more than the workspace allows, and `APIError.MaxFiles()` how many it does.
- **A text or files:** a message left with neither is refused.
- **Posting again** with the same `ID` answers the message stored. When a message is refused, its files can go in another one.
- **A file removed** is no longer shown nor read by the members, but it still exists: its uploader and those who read the edit history still see it. Give it back to the same message, or delete it.
- **An older server** does not change the files: `ErrFilesNotChanged`, once the rest of the edit is made. It refuses an edit of the files alone.

### In a description or a page

`ImageMarkdown` and `AttachmentMarkdown` write the Markdown of a file uploaded without a chat, its name escaped, in a paragraph of its own:

```go
image, err := c.UploadFile(ctx, integration.NewFile{Name: "page.png", MimeType: "image/png", Size: size}, screenshot)
task, err := c.CreateTask(ctx, project, integration.NewTask{
	Name: "Fix the page",
	Description: "It looks broken:" + integration.ImageMarkdown(image.ID, "The broken page") +
		"The logs:" + integration.AttachmentMarkdown(logs.ID, logs.Name),
})
if apiErr, ok := errors.AsType[*integration.APIError](err); ok && errors.Is(err, integration.ErrInvalidFile) {
	log.Printf("not shown: %v", apiErr.InvalidFiles())
}
```

- `SavePage` and `SavePageLive` take them too, for a page or a task's `DescriptionDocument`. A file that cannot be shown refuses the whole save.
- **Scope:** `files:read` (included in `files:write`) to add a file. Those already there stay without it.
- **Text from elsewhere**, such as an email, may hold a link to a file: alone in its paragraph, it counts as one, and the task or page is refused if the file cannot be shown. Break these links before copying such a text: `strings.ReplaceAll(text, "file:", "file :")`.

### In a comment

```go
comment, err := c.CreateTaskComment(ctx, project, task, thread, integration.CommentBody{
	Text:   "Fixed, <@" + alice + ">",
	Images: []integration.CommentImage{{File: image.ID, Alt: "The page, fixed"}},
})
comment, err = c.EditTaskComment(ctx, project, task, comment.ID, integration.CommentBody{Text: "Fixed"})
err = c.DeleteTaskComment(ctx, project, task, comment.ID)
```

- `CreatePageComment`, `EditPageComment` and `DeletePageComment` do the same on a page.
- An empty `thread` opens a new one. Images need no text, and go under it.
- **An edit replaces everything:** give again the images to keep. The files of those left out stay, until `DeleteFile`.
- A bot only edits and deletes its own comments, whatever its role in the project. Comments take images, not attachments.

## Forms

A button can open a form, that BusyPeople draws in each app: the bot describes it with package [`forms`](forms/README.md), and answers each submission with another step, what to correct, or the end.

```go
ask := &forms.Form{
	Title:   forms.Text{"en_US": "Refuse the request", "fr_FR": "Refuser la demande"},
	Context: "request-318", // For the bot only: given back with each submission.
	Groups: []forms.Group{
		{Items: []forms.Item{{
			Type: forms.TypeMultiline, ID: "reason", Required: true,
			Label: forms.Text{"en_US": "Reason", "fr_FR": "Motif"},
		}}},
		{Items: []forms.Item{
			{Type: forms.TypeSubmit, ID: "refuse", Style: forms.StyleDanger, Label: forms.Text{"en_US": "Refuse", "fr_FR": "Refuser"}},
			{Type: forms.TypeCancel},
		}},
	},
}
action := integration.Action{
	Name:   map[string]string{"en_US": "Refuse", "fr_FR": "Refuser"},
	Target: integration.OpenForm("refuse", ask),
}

bot.OnForm("refuse", func(ctx context.Context, e *integration.FormEvent) error {
	if !stillOpen(e.Context) {
		return e.Errors(ctx, nil, forms.Text{"en_US": "This request was already answered"})
	}
	refuse(e.Context, e.Actor.ID, e.Values.String("reason"))
	return e.Done(ctx, forms.Text{"en_US": "Refused"})
})
```

- **Values** follow the form's rules: the server checked them. `String`, `Strings`, `Number` and `Bool` read them by input. They are what a person typed: never trust them further, and never log them.
- **Answers:** `Next(ctx, form)` gives the next step, `Errors(ctx, inputs, message)` keeps the form with what to correct, and `Done(ctx, message, open...)` ends it, opening an item when given one (`integration.OpenTask(id)`).
- **Within 60 seconds**, else the person gets the form back. A handler that takes more than 10 s makes the server send its webhook again (`OnForm` still runs once per submission), or the next events of the WebSocket wait: give long work, such as a call to an AI model, to a goroutine that answers. An answer that comes too late gets `ErrFormAnswered`.
- **Without a form,** `OpenForm(key, nil)` asks the bot for it each time: `e.Opened()` is true, and `Next` answers. For a form that depends on the person or the moment, or bigger than 8 KiB.
- `form.Validate()` tells everything wrong with a form, as the server would. The pickers also need a scope: `chats:read` for chats, `tasks:read` for projects and labels, `pages:read` for pages.
- `Client.AnswerForm` answers from elsewhere than the handler.
- A server older than the forms refuses the message, and a manifest asking for their events.

[`examples/form`](examples/form) books a visit in two steps.

## Pages

An integration with `pages:write` has a folder of its own, which only its bot and the workspace admins see. It creates its pages there, and decides who reads each:

```go
folder, err := client.IntegrationFolder(ctx)
page, err := client.CreatePage(ctx, integration.NewPage{Name: "Minutes", Folder: folder.ID})
_, err = client.SetPageAccess(ctx, page.ID, integration.NewPageAccess{Entries: []integration.PageAccessEntry{
	{Principal: integration.PrincipalUser, PrincipalID: user, Level: integration.LevelView},
}})
_, err = client.PostMessage(ctx, chat.ID, integration.NewMessage{Body: "Here it is: " + client.PageURL(page.ID)})
```

`SetPageAccess` replaces the entries set before. `PageURL` needs the workspace's web address, which the setup keeps (`Installation.WebURL`): it is empty for an installation set up before the SDK kept it, until its setup runs again.

### Writing a page live

A page updated every few seconds, such as a transcript, is written live: the saves replace one version instead of filling the history, and people with the page open see it being written.

```go
live := client.WriteLive(page.ID, 0) // 0: from its latest version.
err = live.Save(ctx, markdown)       // As often as needed.
err = live.Finish(ctx, markdown)     // The last content.
```

- **Give read access only while writing live** (`LevelView` or `LevelComment`): when a member edits the page, the next save is refused (`ErrPageLiveEdited`, then `ErrPageChanged`). Give `LevelEdit` once finished.
- **Versions start at 1**: a page just created has an empty one, and a page made from a template more. `SavePageLive`, which `WriteLive` calls, takes the number of the last one: what the last save returned, or `LatestPageVersion` before the first.
- **End a live writing** with `Finish`, a normal save: the page stops showing as written live, and its followers are told of the new version.
- The page shows as written live for 1 minute after each save. With nothing new to write, save the same content again before.

## Calls

A bot whose manifest has `calls:read` can be invited to calls, in a channel, a task's topic or a meeting. It only listens, and only to the people who accept it: each reads why it joins and the link to its privacy terms, then answers, and may change their mind. The rules are in the server's [chats README](../../internal/pkg/chats/README.md#bots-in-calls).

```go
calls := call.Attend(bot, call.Options{
	Reason:     map[string]string{"en_US": "I write the minutes of this call.", "fr_FR": "J'écris le compte rendu de cet appel."},
	PrivacyURL: map[string]string{"en_US": "https://bot.example.com/privacy"},
	ResumeFor:  5 * time.Minute,
}, func(ctx context.Context, c *call.Call) {
	for s := range c.Speakers() { // Until the call is over.
		go func() {
			for f := range s.Frames() {
				transcribe(s.Name, f.At, f.Opus)
			}
		}()
	}
})
go func() {
	if err := calls.Resume(ctx); err != nil { // Comes back to the calls of a previous run.
		log.Print(err)
	}
}()
```

`Attend` handles the calls' events, whether someone invites the bot during a call or it attends a meeting (it is then invited when the call starts, at each occurrence). `Reason` and `PrivacyURL` are required in English (`en_US`), other languages are optional. A call is a `Call`:

| Method                      | Gives                                                                                                                                                           |
|-----------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Info()`, `Refresh(ctx)`    | What the call is about (chat, task, event, project), who invited the bot, and each participant with their `Answer`                                              |
| `Speakers()`                | Each person heard, once, from their first audio, until the call is over                                                                                         |
| `Start()`                   | When the bot joined: the position 0 of the audio                                                                                                                |
| `Done()`, `Wait()`, `Err()` | The end: no error when the call ended or the bot left it, `ErrRemoved`, `ErrReplaced` (the same bot joined from another process), or why it could not come back |
| `Leave(ctx)`, `Close()`     | Leaves the call; or stops without leaving it, for the next process to `Resume`                                                                                  |

### Coming back after a restart

`Resume` asks each installation for the calls the bot is in or invited to, and joins them. A server may not answer at that moment, for example because it restarts too: without `ResumeFor`, each is asked once, and the bot misses its calls there. With it, `Resume` keeps asking for that long:

- **Each installation on its own**, 16 at once at most: one that answered is not asked again, and one that is down does not delay the others.
- **Pauses** of 0.5 s, doubling up to 30 s, give or take 20%, and at least the `Retry-After` of the server. When it is longer than the time left, `Resume` gives up on the installation at once.
- **Only for what may pass:** no answer, a network error, a `5xx`, a `429`. Not when the installation was removed, integrations are off, a scope is missing or an address is refused. An error of `Accept` counts when it is one of those that may pass, or wraps `ErrRetry`.
- **A call lost meanwhile is not joined again:** one the bot left, or that another process took (`ErrReplaced`).

`Resume` returns once it joined everything or gave up, with the last error of each installation or call that failed; it stops at once when `ctx` ends, and with `Close` and `Leave`. **It can last as long as `ResumeFor`:** run it in its goroutine, or the bot gets no event before it returns. The failed tries are logged with the installation's id.

The same goes after a [gap](#websocket) in the events of an installation, when the bot reads its calls again. Without `ResumeFor`, it asks once, and the error is logged. With it, it keeps asking in the background, while the next events are handled; the errors are only logged, as short reasons, and a call another process took is not taken back.

### Refusing a call

A bot with no use for a call, for example in a workspace not configured yet, refuses it before it joins, so that nobody is asked for their audio for nothing:

```go
call.Options{
	// ...
	Accept: func(ctx context.Context, client *integration.Client, info integration.CallInfo) (call.Decision, error) {
		ready, err := configured(ctx, client.Installation().ID)
		if err != nil || ready {
			return call.Decision{Join: ready}, err
		}
		return call.Decision{Reason: map[string]string{"en_US": "I am not set up in this workspace yet."}}, nil
	},
}
```

| `Accept` answers        | What happens                                                                                                                                                |
|-------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Decision{Join: true}`  | The bot joins, as without `Accept`                                                                                                                          |
| `Decision{Reason: ...}` | The bot refuses the invitation at once. Who invited it is notified, with the reason: by locale, `en_US` required, 500 characters at most, or none           |
| An error                | The bot neither joins nor refuses. The error goes to `WithErrorHandler`, or in those of `Resume`; wrap `ErrRetry` for the server to deliver a webhook again |

- `Accept` is asked once at a time for a call. Return quickly: a handler has 10 seconds, and the invitation lasts 1 minute.
- It is also asked for the calls `Resume` finds, or a gap in the events: the bot leaves one it was in when it refuses, and nobody is notified.
- `Close` and `Leave` end its `ctx` and do not wait for it: the call is then neither joined nor refused.
- `Join` ignores it. A bot that calls `Join` itself refuses with `Client.RefuseCall`.

### Joining in time

**Join within 1 minute of the invitation.** Past it, the invitation expires and who invited the bot is told. `Attend` joins at once, or as soon as `Accept` answers; a bot that calls `Join` itself, from `OnCallInvited`, must not wait. Over the WebSocket, a handler that takes long also delays the events after it.

### The audio

`Speaker.Frames()` gives the Opus packets people's devices send, not decoded, mostly 20 ms each, about 0.2 s after they speak. `Speaker.WriteOgg(w)` writes them as an Ogg Opus file, until the end of the call.

- Each frame has its place in the call (`At`), the same clock for all the speakers. Holes are filled with silence (`Silence`): packets lost, a device that sends nothing in a pause, someone gone or who changed their mind, the bot's own reconnections. The files of `WriteOgg` all start with the call, so they line up.
- A speaker is a person on a device: someone who joins on two devices is two speakers. `External` tells a guest.
- Read all the speakers at the same time. A minute of audio waits for a slow reader, then the oldest is lost.

### What the package does by itself

| Event                                | What happens                                                                                                          |
|--------------------------------------|-----------------------------------------------------------------------------------------------------------------------|
| The connection is lost               | It joins again after 0.5 s, doubling up to 30 s, without a new invitation nor asking people again. The speakers go on |
| The access ends (an hour)            | It is renewed 5 minutes before, on the same connection                                                                |
| Someone changes their mind           | Their audio stops or starts again, by the media server; `OnAnswer` is called                                          |
| The call ends, or the bot is removed | The speakers' frames end, then `Done`                                                                                 |

The bot must reach the media server: a WebSocket to its address, and UDP, or the TURN servers the instance has.

With an [address check](#addresses), a refused address only matters when nothing else works: a media server often gives a private address next to its public one. The bot leaves the call and `Err()` matches `ErrAddressRefused`:

| Refused                                               | The bot leaves                          |
|-------------------------------------------------------|-----------------------------------------|
| The media server's WebSocket                          | At once                                 |
| Audio or TURN addresses, and the audio cannot connect | When connecting fails, after about 30 s |
| The same, in a call whose audio was connected before  | After 3 attempts in a row               |

[examples/recorder](examples/recorder/main.go) records the calls it is invited to, one file per person who accepts, says so on a page written live, and sends the page to who invited it.

## Tests

Package `integrationtest` fakes the server over TLS: `NewServer()`, then `AddInstallation`, `SetupRedirect` (the admin's browser), `SetupRequest` (the setup posted by the server, without a browser), `SettingsRedirect` (the browser of the admin given, opening the settings; `RevokeAdmin` and `ExpireSettings` make its exchange fail), `EmitMessageAction` (someone uses a callback of a message posted), `OpenForm`, `SubmitForm`, `CancelForm`, `TimeOutForm` and `Form` (someone fills in a form of a message posted), `AddMember` (in English and UTC, until `SetMemberLocale` and `SetMemberTimeZone`), `AddProject`, `AddTaskStatus`, `AddTaskLabel`, `AddMilestone` and `AddTask` (the projects, and what their tasks may have), `Tasks` and `TaskDescription` (the tasks as they are now), `Topic` (the topic a bot opened for a task), `SetFileRules` (the size, types, quota and number of files accepted, or no storage), `AddFile` (a file someone else uploaded), `Files`, `MessageFiles` and `Comments` (the files, those of a message and the comments, as they are now), `Emit` and `EmitMessageMention` (an event stored and sent to the open sockets), `Deliver` (a webhook signed as the server signs), `Posted` (what the bots wrote), and failures: `ExpireTokens`, `RateLimit`, `SetOff`, `RotateSecret`, `CloseSockets`. For pages: `Pages`, `EditPage` and `SetPageEdited` (a member writes). For calls: `InviteToCall`, `AnswerCall`, `EndCall`, `RemoveFromCall`, `ExpireInvitation`, `CallJoins`, `CallRefused`, `SetCallICEServers` (the STUN and TURN servers of the next calls). Give the bot its client: `integration.WithHTTPClient(fake.Client())`. The SDK's own tests run the examples' bot through it, by webhook and over the WebSocket, and share a signature test vector with the server's `integrations.SignWebhook` test, so both sides keep signing alike.

Package `integrationtest/calltest` adds the media server of the calls, with real WebRTC audio: its WebSocket is on the loopback address, the audio on the machine's own addresses, so a bot with an [address check](#addresses) must accept both. `SetCandidates` gives the bots other addresses for the audio. It is a package of its own, to compile the WebRTC library only where it is needed:

```go
fake := integrationtest.NewServer()
media := calltest.NewServer(fake)
presence, _ := fake.InviteToCall(installation, alice, nil)
voice := media.Speak(presence, alice, "laptop")
fake.AnswerCall(presence, alice, "accepted")
voice.Play(packets...) // Also Pause, Lose, Leave; media.Drop cuts the bot's connection.
fake.EndCall(presence, "initiator")
```

## Options

| Option                             | Default                    | Does                                                        |
|------------------------------------|----------------------------|-------------------------------------------------------------|
| `WithHTTPClient(c)`                | 30 s timeout               | Setup, tokens, REST, and the WebSocket's TLS configuration  |
| `WithLogger(l)`                    | Text on stderr             | Where the SDK logs                                          |
| `WithRateLimitRetries(n, maxWait)` | No retry                   | Waits a `429`'s `Retry-After` (at most `maxWait`) `n` times |
| `WithDeduper(d)`                   | 10,000 ids in memory       | Drops the events already handled                            |
| `WithAPIURLCheck(fn)`              | https, or http on loopback | Accepts the `api_url` of a setup                            |
| `WithAddressCheck(fn)`             | Every address              | Accepts the [addresses](#addresses) the SDK connects to     |
| `WithOnInstall(fn)`                | None                       | Runs after a setup saved the credentials                    |
| `WithSettings(fn)`                 | None                       | Gives the integration a [settings page](#settings)          |
| `WithErrorHandler(fn)`             | Logs                       | Receives the handlers' errors                               |
| `WithWebhookConcurrency(n)`        | 16                         | Webhook events handled at once; the others wait             |

## Developing a bot locally

A production server only takes https manifests on public addresses. A development server lets your bot run on your machine once an instance admin turns on the instance setting `integrations.allow_local` (category `integrations`): the manifest, setup page and webhook may then be plain http on `localhost` or your network.

1. Turn on `integrations.enabled` and `integrations.allow_local` (instance), then the integrations of your workspace (workspace setting `integrations.enabled`).
2. Run your bot with `BaseURL: "http://localhost:8080"` (the examples read `BASE_URL`): `BASE_URL=http://localhost:8080 go run ./examples/hello-ws`.
3. In the web app, add the integration with the manifest URL `http://localhost:8080/manifest.json`, approve it, and follow the setup: the browser goes to your bot's setup page, which exchanges the code with the server and sends you back.
4. Mention the bot (`@hello`) in a channel it is a member of, or open a direct chat with it.

With [`WebSocket`](#websocket) delivery, nothing has to reach your bot but the browser during the setup. With webhooks, the server must reach your bot's address: `localhost` when both run on the same machine.

## Development

The module is checked from the repository's root: `make sdk-lint` (`go mod tidy`, golangci-lint with the root's configuration, funclayout, licenses) and `make sdk-test` (tests with the race detector), both part of `make lint` and `make test`, so of CI. The server's `Test_Settings_SDK_SQL` runs a bot of this package against the server's own routes, on a real database. The release workflow tags it with each release of the server (see [CONTRIBUTING.md](../../CONTRIBUTING.md#releases)).

## Dependencies

| Dependency                                                                  | Description                                                                |
|-----------------------------------------------------------------------------|----------------------------------------------------------------------------|
| Standard library                                                            | HTTP, JSON, HMAC, logs (`log/slog`)                                        |
| `github.com/gorilla/websocket`                                              | The realtime WebSocket client, and the signaling of calls                  |
| `github.com/pion/webrtc/v4`, `ice/v4`, `interceptor`, `rtp`, `transport/v5` | The audio of calls, compiled by `call` and `integrationtest/calltest` only |
