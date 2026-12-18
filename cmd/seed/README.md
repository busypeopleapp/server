# seed

Fills a development database with fake data: plans, workspaces, users, projects, tasks and notifications. It writes straight to the database through the repository (no REST, no broker events, no caches), so run it on a development database only.

## Usage

Run it from the repository root, with the database settings loaded:

```sh
set -a; . ./.env; set +a
go run ./cmd/seed -t <type> [-n <count>] [-email <address>]
```

| Flag     | Default | Description                                                                                      |
|----------|---------|--------------------------------------------------------------------------------------------------|
| `-t`     |         | Type to seed, required: `plans`, `workspaces`, `users`, `projects`, `tasks` or `notifications`   |
| `-n`     | `100`   | How many to create                                                                               |
| `-email` |         | `notifications` only: the user to notify, across all the workspaces they are an active member of |

Each type builds on what is already in the database, so seed in this order:

```sh
go run ./cmd/seed -t plans -n 20
go run ./cmd/seed -t workspaces -n 50
go run ./cmd/seed -t users -n 2000      # optional when users exist: workspaces take members from them
go run ./cmd/seed -t projects -n 1900   # -n is a total across all workspaces
go run ./cmd/seed -t tasks -n 50000     # -n is a total across all projects
go run ./cmd/seed -t notifications -n 5000                     # random active members
go run ./cmd/seed -t notifications -n 30 -email me@example.com # one user, across their workspaces
```

The seed never deletes anything: run it again to add more.

## What each type creates

| Type         | Needs                       | Creates                                                                                                                                                                                                                                                                                                                                                                                                               |
|--------------|-----------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `plans`      | nothing                     | Plans with random usage limits (users, storage, messages, projects, documents, call size, call hours, each set on 50–80% of them), a description (~60%), the `chats`, `calendars` and `documents` features and the documents' sub-features (co-editing, comments, approvals, templates, imports, exports) (~70% each) and limits on workspace settings, documents' versions kept and export size included (~50% each) |
| `workspaces` | nothing (plans, users used) | Workspaces with a description (~70%), one of the existing plans (~75%, when there are plans) and 20–200 of the existing active users as members, with workspace names; the first member is an admin, and ~10% of the others                                                                                                                                                                                           |
| `users`      | workspaces                  | Users with a seed email address, a random locale, a password (~60%), instance admins (~5%), inactive ones (~5%) and instance names (~80%); each joins 0 to 5 random workspaces (admin ~10%), with workspace names                                                                                                                                                                                                     |
| `projects`   | workspaces with members     | Projects spread round-robin over the workspaces that have active members, each with 10–80% of the workspace's active members (at least one), ~10% of them admins (at least one), and its documents folder in `/projects` (created when missing), with its access: members edit, admins manage                                                                                                                         |
| `tasks`      | projects                    | Tasks spread round-robin over all projects: sub-tasks (~10%), assignee (~40%), creator (~80%), status (~30%), due date (~35%), completed (~10%), archived (~5%); every task has its (empty) description document, as the server creates                                                                                                                                                                               |

Seeded users get addresses on the `seeduserdonotsendmail-` domain prefix (`mailing.SeedUserEmailDomainPrefix`): the mail outbox marks their mails as sent without calling the SMTP server, so a seeded environment never mails real people.

The `plans` type registers the features and limits of the `chats`, `calendars` and `documents` packages (it references their constants), so its plans use the same keys as the server.

| `notifications` | active members | `document.mention` notifications: for the `-email` user, round-robin over their workspaces, else for random active members; by another member of the workspace (when there is one), about one of its pages (a random id when it has none), created within the last 3 days, ~30% read. Not emailed yet, so the digest picks them up |

## Configuration

The seed reads the database and log settings of the server.

| Variable                      | Type     | Default                                                                                                       | Validation                       | Description                          |
|-------------------------------|----------|---------------------------------------------------------------------------------------------------------------|----------------------------------|--------------------------------------|
| `DB_DSN`                      | `string` | `host=localhost user=busypeople password=busypeople dbname=busypeople port=5432 sslmode=disable TimeZone=UTC` |                                  | Database to seed                     |
| `DB_CONNECTION_TIMEOUT`       | `int32`  | `5000`                                                                                                        | 10–60000                         | Connection timeout, in milliseconds  |
| `DB_MAX_CONNECTIONS`          | `int32`  | `10`                                                                                                          | 1–1000                           | Pool size                            |
| `DB_MAX_CONNECTIONS_LIFETIME` | `int32`  | `3600000`                                                                                                     | 1000–86400000                    | Connection lifetime, in milliseconds |
| `LOG_LEVEL`                   | `string` | `info`                                                                                                        | `debug`, `info`, `warn`, `error` | Log level (progress every 500 items) |
| `LOG_PRODUCTION`              | `bool`   | `false`                                                                                                       |                                  | JSON logs                            |

See the [db](../../internal/pkg/db/README.md) and [log](../../internal/pkg/log/README.md) packages.

## Dependencies

| Dependency                                            | Description                                          |
|-------------------------------------------------------|------------------------------------------------------|
| [`db.Handler`](../../internal/pkg/db/README.md)       | Database access (repository queries, raw ID lookups) |
| [`chats`](../../internal/pkg/chats/README.md)         | Plan feature and limit keys                          |
| [`calendars`](../../internal/pkg/calendars/README.md) | Plan feature key                                     |
| [`mailing`](../../internal/pkg/mailing/README.md)     | Seed email domain prefix                             |
| `github.com/brianvoe/gofakeit/v7`                     | Fake names, companies, sentences and numbers         |
