# mailing

Outgoing email delivery through SMTP with an outbox pattern for reliable, batched sending.

## Overview

The `mailing` package queues emails into a database outbox and delivers them in periodic batches via an SMTP client. It self-configures from application settings (stored in the `settings` module), reloads automatically when mailing-related settings change, and supports retry logic for failed deliveries.

## How it works

1. **Queueing** -- Callers use `NewMail()` to validate a message and insert it into the `mails` table.
2. **Outbox ticker** -- A background goroutine runs every 10 seconds, fetching unsent mails up to the configured volume.
3. **Delivery** -- Each mail is rendered from embedded templates (text + HTML), addressed using cached user/workspace data, and sent through the SMTP client.
4. **Retry / fatal** -- On failure, the mail is retried up to `mailing.outbox.retry` times, then marked fatal.
5. **Forgetting** -- A mail to someone without an account (`Address`) is deleted once sent or given up, or an hour after it expired unsent: it holds their address and their links.
6. **Settings reload** -- A broker handler listens for `SettingUpdated` messages with a `mailing.*` prefix and rebuilds the SMTP client.

## Handler interface

| Method    | Description                                       |
|-----------|---------------------------------------------------|
| `Enabled` | Returns whether mailing is enabled (from setting) |
| `NewMail` | Validates and inserts a message into the outbox   |

## Settings

| Key                        | Type   | Default                        | Description                                   |
|----------------------------|--------|--------------------------------|-----------------------------------------------|
| `mailing.enabled`          | bool   | `false`                        | Enable/disable mailing                        |
| `mailing.from.address`     | string | `noreply@dev.busypeople.email` | Sender email address                          |
| `mailing.from.name`        | string | `BusyPeople`                   | Sender display name                           |
| `mailing.help_links`       | bool   | `true`                         | Link every email to its documentation page    |
| `mailing.legal_text`       | string | `""`                           | Last footer line (who sends); none when empty |
| `mailing.outbox.retry`     | uint8  | `0`                            | Max retries for a failed email (0 = no retry) |
| `mailing.outbox.volume`    | uint32 | `100`                          | Emails per batch (every 10s)                  |
| `mailing.smtp.address`     | string | `""`                           | SMTP server hostname                          |
| `mailing.smtp.port`        | uint16 | `587`                          | SMTP server port                              |
| `mailing.smtp.user`        | string | `""`                           | SMTP username                                 |
| `mailing.smtp.password`    | string | `""` (sensitive)               | SMTP password (encrypted at rest)             |
| `mailing.smtp.localname`   | string | `localhost`                    | Hostname sent with HELO                       |
| `mailing.smtp.ssl`         | bool   | `false`                        | Force SSL connection                          |
| `mailing.smtp.sslnoverify` | bool   | `false`                        | Skip SSL certificate verification             |
| `mailing.smtp.debug`       | bool   | `false`                        | Enable debug logging for the SMTP client      |

## Message structure

A mail carries what it says, not how it looks: the templates render the HTML and the text bodies from the same `MessageData`.

```go
msg := &mailing.Message{
    Recipient:  userID,
    Workspace:  types.NullIDV7{Valid: true, IDV7: wsID}, // optional
    Subject:    "5 unread notifications in Northwind",
    Expiration: time.Now().Add(24 * time.Hour),
    Template:   "notifications_digest", // the kind of mail, for metrics: static, [a-z][a-z0-9_]*
    Data: &mailing.MessageData{
        Lang:        "en",
        PreviewText: "Ada mentioned you in Specs",
        Workspace:   &mailing.MessageWorkspace{Name: "Northwind", Initial: "N"},
        Title:       "5 unread notifications",
        Items: []mailing.MessageItem{{
            Kind: mailing.ItemMention, Text: "Ada mentioned you in Specs", Subject: "Specs",
            Place: "Documents", At: "09:41",
        }},
        More:       "+4 more notifications",
        Action:     &mailing.MessageDataLink{Text: "Open my notifications", Link: "/notifications"},
        FooterNote: "You can choose to get these emails once a day...",
        ContactPreferences: mailing.MessageDataLink{Text: "Preferences", Link: "/preferences#emails"},
    },
}
```

| Field                             | Shown as                                                                                                                       |
|-----------------------------------|--------------------------------------------------------------------------------------------------------------------------------|
| `Layout`                          | `""` (ledger, the default) or `pass` (invitations)                                                                             |
| `Lang`                            | The HTML's `lang`                                                                                                              |
| `Workspace`                       | Header: "BusyPeople / name"; the pass's band, with the initial                                                                 |
| `Label`                           | The small caption above the workspace name on a pass ("Invitation")                                                            |
| `Title`, `Lead`                   | Headline and the line under it                                                                                                 |
| `Lines`                           | Paragraphs                                                                                                                     |
| `Facts`                           | Label and value rows (`Mono` for addresses, dates); columns on a pass                                                          |
| `Items`                           | Rows: time (`At`), a marker colored by `Kind`, the sentence with `Subject` in bold, `Key` chip, `Place` and `Excerpt` under it |
| `More`                            | The rows left out                                                                                                              |
| `Action`                          | The button; written out in the footer after `ButtonHelp`                                                                       |
| `Secondary`                       | A link beside the button                                                                                                       |
| `Choices`                         | Buttons of the same weight above the action, on a ledger: the answers to an invitation                                         |
| `Notes`                           | Small print under the actions                                                                                                  |
| `Help`                            | The page of the documentation about it, a link under the notes                                                                 |
| `FooterNote`                      | First footer line (how often a digest comes)                                                                                   |
| `LegalText`, `ContactPreferences` | Last footer line                                                                                                               |
| `Calendar`                        | Not shown: an iCalendar document (`METHOD:PUBLISH`), attached as `invite.ics`                                                  |

A mail goes to a user (`Recipient`) or to the email address of someone without an account (`Address`), never both.

`ContactPreferences` is only for the mails their reader can turn off: the notifications and chat digests, which link to the web app's preferences. The others are always sent, so they have none. `LegalText` is not queued: sending sets it from `mailing.legal_text`, the same text in every language, and a mail without it has no such line.

The calendar file is published (`METHOD:PUBLISH`), not requested: with `REQUEST`, calendar apps show answer buttons of their own, whose answers go by mail, which the server does not receive.

Every mail has a `Help`: the page of the [user documentation](https://docs.busypeople.app) about what it says, in the mail's language, in English when the documentation is not written in it. The pages are in [`mails/docs.go`](mails/docs.go); a page that moves there must change here too. An instance turns these links off with `mailing.help_links`, read when the mail is sent.

Links opened before signing in (an invitation, a password reset, a signup confirmation) carry the recipient's language as `?locale=fr_FR` (`mails.LocaleParam`), so the page shows in it. Links can be relative (`/path`) or absolute (`https://...`). Relative links are resolved using the `app_domain` and `insecure_mode` settings, on the mail's workspace (`<slug>.<domain>`), or on the instance admin UI (`admin.<domain>`) for a mail without a workspace: never on the bare domain.

Mails queued before this shape carry `Salutation`, `BeforeLines`, `AfterLines` and `GoodBye`: sending turns them into `Lines` and `Notes`.

## Templates

Email bodies are rendered from embedded Go templates in `templates/`, with its functions (`stress` cuts a sentence around its subject, `dot` gives a kind's marker color):

| File                                                   | Format | Description                                                                                                       |
|--------------------------------------------------------|--------|-------------------------------------------------------------------------------------------------------------------|
| [`text.tpl`](templates/text.tpl)                       | text   | Plain-text fallback                                                                                               |
| [`html.tpl`](templates/html.tpl)                       | HTML   | Ledger (white, hairline rows, monospace times, black button) and pass (the workspace as a pass) layouts           |
| [`busypeople-logo.png`](templates/busypeople-logo.png) | PNG    | The logo, embedded in every mail and shown by `cid:busypeople-logo.png`, so clients show it without remote images |

The HTML is tables with inline styles, light only (`color-scheme: light`), 520 px wide at most.

## Metrics

Declared in [metrics.go](metrics.go) (`bp_mailing_mails_...`). The two gauges read the mail outbox once a second at most, and are the same on every instance: read them with `max()`.

| Metric                   | Type      | Labels     | Description                                                                                                                                                                      |
|--------------------------|-----------|------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `queued_total`           | counter   | `template` | Mails queued, by the `Template` of the message (the kind of mail, `other` when it names none); counted before the commit of the caller's transaction, so a rollback still counts |
| `sent_total`             | counter   | `result`   | Send attempts: `sent`, `skipped` (a seeded user's address, or a bot's on `bots.invalid`, no SMTP), `retried` (it will be tried again) or `failed` (given up)                     |
| `dial_failures_total`    | counter   |            | Times the SMTP server could not be reached; the batch waits for the next run                                                                                                     |
| `send_duration_seconds`  | histogram |            | Time the SMTP server takes to accept a mail                                                                                                                                      |
| `pending`                | gaugefunc |            | Mails waiting to be sent                                                                                                                                                         |
| `oldest_pending_seconds` | gaugefunc |            | Age of the oldest of them                                                                                                                                                        |
| `expired_last_hour`      | gaugefunc |            | Mails that expired unsent in the last hour: never sent nor failed, they leave the backlog                                                                                        |

## Health check

`CheckHealth`, registered as the `mailing` check of the [readiness](../health/README.md), looks at the mailer, the outcome of the last connection to the SMTP server (kept by the outbox processor, cleared when the settings change) and the mail backlog. It never connects to the SMTP server itself. Mails wait in the outbox, so it is never red. Mails are late when one waits `health.mailing.max_age`, a [health setting](../health/healthsettings/README.md) of 5 minutes by default:

| Status   | When                                                                                                    |
|----------|---------------------------------------------------------------------------------------------------------|
| `green`  | Mailing is disabled, or the mailer is configured, the last connection succeeded and no mail is late     |
| `yellow` | The mailer is not configured, the last connection failed, mails are late, or the backlog cannot be read |

`EvaluateHealth` holds this table.

## Dependencies

| Dependency                                     | Description                                    |
|------------------------------------------------|------------------------------------------------|
| [`broker.Handler`](../broker/README.md)        | Listens for settings updates to reload client  |
| [`cachestore.Storer`](../cachestore/README.md) | Cached user/workspace lookups for email builds |
| [`db.Handler`](../db/README.md)                | Database access for outbox operations          |
| [`settings.Handler`](../settings/README.md)    | All mailing configuration                      |
| `*zap.Logger`                                  | Structured logging                             |

## fx integration

```go
fx.New(
    mailing.Module,
    // ...
)
```

The module registers `OnStart` (initializes SMTP client, starts outbox ticker, registers broker handler) and `OnStop` (stops ticker, unregisters broker handler) lifecycle hooks.
