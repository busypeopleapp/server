<p align="center">
  <img src=".github/assets/logo.svg" alt="BusyPeople" width="120">
</p>

<h1 align="center">BusyPeople Server</h1>

<p align="center">
  <a href="https://github.com/busypeopleapp/server/actions/workflows/checks.yml"><img src="https://github.com/busypeopleapp/server/actions/workflows/checks.yml/badge.svg?branch=next" alt="Checks"></a>
  <a href="https://github.com/busypeopleapp/server/releases/latest"><img src="https://img.shields.io/github/v/release/busypeopleapp/server" alt="Latest release"></a>
  <a href="https://pkg.go.dev/busypeople.tech/server"><img src="https://pkg.go.dev/badge/busypeople.tech/server.svg" alt="Go Reference"></a>
  <a href="LICENSE.md"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License"></a>
</p>

The API server of BusyPeople, an open source workspace for teams that you can host yourself: projects and tasks, documents, chats, calls and calendars in one place. You can use it, deploy it, change it and contribute to it under the [MIT License](LICENSE.md).

This repository is the Go backend: the REST API, the realtime events, the media servers of calls, and an [MCP server](internal/pkg/mcp/README.md) that lets AI apps work in a workspace. The web app is in [`busypeopleapp/web`](https://github.com/busypeopleapp/web).

- **Run your own instance:** follow the [Docker Compose example](deployments/compose/README.md), which runs the server and the [web app](https://github.com/busypeopleapp/web).
- **Develop:** start with the quick start below, then read [CONTRIBUTING.md](CONTRIBUTING.md).
- **Extend it:** write a bot with the [integration SDK](pkg/integration/README.md), or sell workspaces from [your own SaaS](internal/pkg/saas/README.md).

## Quick start

```sh
make prepare        # install hooks, clean, fetch deps, generate code
make build          # build platform binaries into dist/
make test           # run all tests
make lint           # format + lint (SQL then Go)
```

Generated code (`*.gen.go`, `*.sql.go`, `*.enum.go`, `*.pb.go`, mocks included) is gitignored and never committed. Run `make generate` after cloning (`make prepare` does it) and after pulling changes to SQL queries, route inputs, enums or interfaces. Until then the code does not build and your editor reports missing symbols. The pre-commit hook and `make lint` reject generated files.

Start the server, once its services and its `.env` are ready (see [Set up](CONTRIBUTING.md#set-up)):

```sh
set -a; . ./.env; set +a         # load the configuration
go run cmd/server/main.go init   # first-time initialization
go run cmd/server/main.go        # run
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). In short: fork the project, work on a branch and open a pull request to `next`; `next` (the next release) and `main` (released code) are protected, a maintainer must approve it and its checks (`make generate`, `make lint`, `make test`) must pass before merging, and a workflow regenerates `CHANGELOG.md` after each merge.

Only BusyPeople maintainers publish releases; contributors have nothing to do for them. A release is a run of the `Release` workflow, which releases `next` and moves `main` to it (`gh workflow run release.yml -f version=v1.2.3`, see [Releases](CONTRIBUTING.md#releases)). The changelog and release workflows commit to `next`, move `main` and tag as the organization's release bot GitHub App (`RELEASE_BOT_CLIENT_ID` variable and `RELEASE_BOT_PRIVATE_KEY` secret), the only actor allowed past the protection of `next` and `main`.

### The next branch

`next` gathers the next release, and `main` only holds released code. Branch from `next` and open your pull request into it; only a hotfix starts from `main`. Merging into `next` releases nothing. See [CONTRIBUTING.md](CONTRIBUTING.md#releases) for releases, and the [`next-branch` skill](skills/next-branch/SKILL.md) for a summary, with the versions of our other packages each branch accepts.

## Requirements

- Go, at the version in [`go.mod`](go.mod) (currently 1.27.4) or later
- PostgreSQL
- Redis or a compatible server such as Valkey (used by the development setup); without it the server keeps running with caching disabled
- A message broker: RabbitMQ (AMQP 1.0, used by the development setup) or Azure Service Bus (see [`broker`](internal/pkg/broker/README.md))
- Optional: object storage for uploaded files, S3-compatible (such as MinIO, used by the development setup) or Azure Blob Storage; storages can also use the local filesystem (see [`storage`](internal/pkg/storage/README.md))
- Optional: a [Gotenberg](https://gotenberg.dev) service for PDF exports of documents (used by the development setup); without it, PDF exports are disabled
- Optional: [mermaid-cli](https://github.com/mermaid-js/mermaid-cli) (`mmdc`) to draw Mermaid diagrams in HTML, PDF and Word exports of documents; without it, exports show a placeholder instead. Install it on your machine for local development, and next to the server in production (see [`internal/pkg/mermaid`](internal/pkg/mermaid/README.md)):
  - macOS: `brew install mermaid-cli`, then the headless Chrome it needs, which Homebrew does not install. Without it every diagram fails with `Could not find chrome-headless-shell (ver. 156.0.8078.47)`; install the version the error names with `npx @puppeteer/browsers install chrome-headless-shell@156.0.8078.47 --path ~/.cache/puppeteer` (see [Troubleshooting](internal/pkg/mermaid/README.md#troubleshooting))
  - elsewhere, with Node.js: `npm install -g @mermaid-js/mermaid-cli`
- For calls: the [SFU](cmd/sfu/README.md) and the [TURN server](cmd/turn/README.md), released next to the server. In development the SFU can run inside the API server (`SFU_EMBEDDED=true`)
- GNU gettext (`msginit`, `msgmerge`) for i18n updates
- Docker, to run the development services from [`deployments/dev-compose.yaml`](deployments/dev-compose.yaml)

## Make targets

| Target                           | Description                                                                                                            |
|----------------------------------|------------------------------------------------------------------------------------------------------------------------|
| `make prepare`                   | Install hooks, clean, fetch deps, generate code                                                                        |
| `make build`                     | Cross-compile the released binaries (`server`, `sfu`, `turn`) into `dist/`, with third-party licenses                  |
| `make test`                      | Run all tests, the SDK modules included                                                                                |
| `make lint`                      | Generated files check, SQL lint, Go format and lint, custom vet tools, SDK lint, license check                         |
| `make generate`                  | Run sqlc, `go generate`, the list of third-party licenses, formatting and mocks                                        |
| `make mocks`                     | Regenerate test mocks only (mockery)                                                                                   |
| `make licences-generate`         | List the third-party packages shipped, with their license texts ([`cmd/licences/`](cmd/licences/README.md))            |
| `make deps`                      | Download Go module dependencies                                                                                        |
| `make ci`                        | What CI runs: `prepare`, `lint`, `test`                                                                                |
| `make sdk-lint`, `make sdk-test` | Lint and test the SDK modules alone ([integration](pkg/integration/README.md), [saasclient](pkg/saasclient/README.md)) |
| `make go-doc`                    | Serve the Go documentation on <http://localhost:6060>                                                                  |
| `make go-cover`                  | Generate a filtered test coverage report                                                                               |
| `make image-binaries`            | Build the static binaries of the container image (released commands and goose), with their license texts               |
| `make license-check`             | Fail on forbidden, restricted (GPL, AGPL) or unknown dependency licenses, and on missing license texts                 |
| `make licenses`                  | Save dependency licenses, notices and MPL sources into `dist/third_party_licenses/`                                    |
| `make i18n-update`               | Extract translatable strings and update the `.po` files                                                                |
| `make db-migrate`                | Apply all pending database migrations (needs `configs/goose.env`)                                                      |
| `make db-reset`                  | Roll back all migrations to zero                                                                                       |
| `make db-next`                   | Apply the next single migration                                                                                        |
| `make db-prev`                   | Roll back the last migration                                                                                           |
| `make swagger-ui-update`         | Update the embedded Swagger UI to the latest release ([`thirdparty/`](thirdparty/README.md))                           |
| `make changelog`                 | Regenerate `CHANGELOG.md` from git history (a workflow does it on `next`)                                              |
| `make release-notes`             | Print the changelog section of one release (`TAG=...`), for its GitHub release                                         |

## Project structure

```
server/
├── cmd/                    # Executables and tools
├── configs/                # Tool configuration (golangci, sqlc, mockery, goose, git-chglog)
├── db/migrations/          # SQL migration files (Goose)
├── deployments/            # Container image, development services, Compose deployment example
├── internal/pkg/           # Core server packages (not importable externally)
├── locales/                # Gettext translation files (.pot/.po)
├── pkg/                    # SDK modules for apps and integrations, and shared packages
├── scripts/                # Development scripts
├── skills/                 # Guides for AI coding agents
├── testhelpers/            # Shared test utilities and generated mocks
└── thirdparty/             # Embedded third-party assets
```

### [`cmd/`](cmd/)

| Directory                                                       | Description                                                                  |
|-----------------------------------------------------------------|------------------------------------------------------------------------------|
| [`cmd/server/`](cmd/server/README.md)                           | Main application binary: the REST API, realtime, MCP, CalDAV and the workers |
| [`cmd/sfu/`](cmd/sfu/README.md)                                 | SFU of calls (`pion/webrtc`), standalone for production                      |
| [`cmd/turn/`](cmd/turn/README.md)                               | STUN/TURN server of calls (`pion/turn`)                                      |
| [`cmd/seed/`](cmd/seed/README.md)                               | Fills a development database with fake data                                  |
| [`cmd/inputs/`](cmd/inputs/README.md)                           | Code generator for route input parsers                                       |
| [`cmd/licences/`](cmd/licences/README.md)                       | Lists the third-party packages shipped, with their license texts             |
| [`cmd/xgettext/`](cmd/xgettext/README.md)                       | Extracts translatable strings from Go source                                 |
| [`cmd/locales-update/`](cmd/locales-update/README.md)           | Creates and merges `.po` translation files                                   |
| [`cmd/sqlcheck/`](cmd/sqlcheck/README.md)                       | Style linter for SQL migrations                                              |
| [`cmd/analysis/funclayout/`](cmd/analysis/funclayout/README.md) | Custom `go vet` analyzer for declaration order                               |
| [`cmd/githooks/commitmsg/`](cmd/githooks/commitmsg/README.md)   | Commit message linter (scope validation)                                     |
| [`cmd/githooks/precommit/`](cmd/githooks/precommit/README.md)   | Pre-commit hook (generated files, linting)                                   |

### [`internal/pkg/`](internal/pkg/)

Core packages, not importable outside the module.

| Package                                                                 | Description                                                             |
|-------------------------------------------------------------------------|-------------------------------------------------------------------------|
| [`adminlogs`](internal/pkg/adminlogs/README.md)                         | Append-only audit log of admin operations                               |
| [`auth`](internal/pkg/auth/README.md)                                   | Authentication (JWT, sessions, Argon2id passwords)                      |
| [`broker`](internal/pkg/broker/README.md)                               | Message broker with outbox, on RabbitMQ (AMQP 1.0) or Azure Service Bus |
| [`cachestore`](internal/pkg/cachestore/README.md)                       | Redis cache layer                                                       |
| [`caldav`](internal/pkg/caldav/README.md)                               | Read-only CalDAV access to members' calendars                           |
| [`calendars`](internal/pkg/calendars/README.md)                         | Calendars, events and repeating events                                  |
| [`callcontrol`](internal/pkg/callcontrol/README.md)                     | Control protocol between the API and the SFU and TURN servers           |
| [`callnodes`](internal/pkg/callnodes/README.md)                         | Registry of the SFU and TURN servers of calls, and keys of their tokens |
| [`chats`](internal/pkg/chats/README.md)                                 | Direct chats, groups, channels, topics and messages                     |
| [`db`](internal/pkg/db/README.md)                                       | PostgreSQL connection (read/write split) and pgtype helpers             |
| [`db/repository`](internal/pkg/db/repository/README.md)                 | sqlc-generated queries and models                                       |
| [`docexport`](internal/pkg/docexport/README.md)                         | Renders documents for HTML, PDF and Word exports                        |
| [`documents`](internal/pkg/documents/README.md)                         | Documents base: folder tree, pages and versioned snapshots              |
| [`e2ee`](internal/pkg/e2ee/README.md)                                   | End-to-end encryption identities of private chats (MLS)                 |
| [`erasures`](internal/pkg/erasures/README.md)                           | Erasure of a member's data (GDPR)                                       |
| [`exports`](internal/pkg/exports/README.md)                             | Exports of a member's data (GDPR)                                       |
| [`files`](internal/pkg/files/README.md)                                 | Uploaded files and image renditions                                     |
| [`geoip`](internal/pkg/geoip/README.md)                                 | Locates IP addresses (country, region, city), database updated weekly   |
| [`gotenberg`](internal/pkg/gotenberg/README.md)                         | HTML to PDF through Gotenberg (optional)                                |
| [`groups`](internal/pkg/groups/README.md)                               | Groups of members                                                       |
| [`guests`](internal/pkg/guests/README.md)                               | People invited by email from outside the workspace                      |
| [`health`](internal/pkg/health/README.md)                               | Health checks of the modules                                            |
| [`health/healthsettings`](internal/pkg/health/healthsettings/README.md) | Durations and thresholds of the health checks                           |
| [`i18n`](internal/pkg/i18n/README.md)                                   | Internationalization (gettext)                                          |
| [`initialization`](internal/pkg/initialization/README.md)               | First-run setup (wizard or unattended)                                  |
| [`integrationevents`](internal/pkg/integrationevents/README.md)         | Publishes the workspace changes integrations may hear about             |
| [`integrations`](internal/pkg/integrations/README.md)                   | Third-party integrations and their bots: events, webhooks, sockets      |
| [`integrations/botviews`](internal/pkg/integrations/botviews/README.md) | Pages and events as a bot sees them                                     |
| [`invitations`](internal/pkg/invitations/README.md)                     | Invites people without a password: by email, or with a link             |
| [`iplimiter`](internal/pkg/iplimiter/README.md)                         | Caps the WebSockets an IP address opens                                 |
| [`labels`](internal/pkg/labels/README.md)                               | Labels of tasks and pages, and the label filter language                |
| [`licences`](internal/pkg/licences/README.md)                           | Third-party packages shipped, with their license texts                  |
| [`log`](internal/pkg/log/README.md)                                     | Structured logging (zap)                                                |
| [`mailing`](internal/pkg/mailing/README.md)                             | Email sending with outbox and SMTP                                      |
| [`mailing/handlers`](internal/pkg/mailing/handlers/README.md)           | Broker handlers that send emails                                        |
| [`mcp`](internal/pkg/mcp/README.md)                                     | MCP server of each workspace, for AI apps                               |
| [`memberpictures`](internal/pkg/memberpictures/README.md)               | Profile pictures of workspace members                                   |
| [`mermaid`](internal/pkg/mermaid/README.md)                             | Draws Mermaid diagrams with mermaid-cli (optional)                      |
| [`metrics`](internal/pkg/metrics/README.md)                             | Prometheus metrics                                                      |
| [`metrics/exporter`](internal/pkg/metrics/exporter/README.md)           | Serves the metrics to Prometheus                                        |
| [`metrics/exportersettings`](internal/pkg/metrics/exportersettings)     | Configures the metrics server from the instance settings                |
| [`migrate`](internal/pkg/migrate/README.md)                             | Applies the pending database migrations (`server migrate`)              |
| [`notifications`](internal/pkg/notifications/README.md)                 | Members' notifications                                                  |
| [`oauth`](internal/pkg/oauth/README.md)                                 | OAuth 2.1 authorization server of the workspaces                        |
| [`oauthserver`](internal/pkg/oauthserver/README.md)                     | OAuth 2.1 endpoints                                                     |
| [`onboarding`](internal/pkg/onboarding/README.md)                       | The "Get set up" checklist of members                                   |
| [`plans`](internal/pkg/plans/README.md)                                 | Plans of workspaces                                                     |
| [`projectevents`](internal/pkg/projectevents/README.md)                 | Live events of projects                                                 |
| [`projects`](internal/pkg/projects/README.md)                           | Projects, boards, tasks, milestones and sprints                         |
| [`pulse`](internal/pkg/pulse/README.md)                                 | What changed in a workspace (Pulse page)                                |
| [`realtime`](internal/pkg/realtime/README.md)                           | WebSocket connections and live events                                   |
| [`rest`](internal/pkg/rest/README.md)                                   | HTTP server (gorilla/mux, typed routing, OpenAPI)                       |
| [`rest/route`](internal/pkg/rest/route/README.md)                       | Route types, options and response helpers                               |
| [`rest/resterrors`](internal/pkg/rest/resterrors/README.md)             | Typed REST errors with HTTP status mapping                              |
| [`rest/labelsrest`](internal/pkg/rest/labelsrest/README.md)             | Label outputs and filters shared by resources                           |
| [`rest/guestsrest`](internal/pkg/rest/guestsrest/README.md)             | REST outputs and errors shared about guests                             |
| [`rest/callsrest`](internal/pkg/rest/callsrest/README.md)               | Call outputs shared by resources, for members and guests                |
| [`rest/statusesrest`](internal/pkg/rest/statusesrest/README.md)         | Task status outputs, bodies and errors shared by resources              |
| [`rest/viaapprest`](internal/pkg/rest/viaapprest/README.md)             | AI app attribution shared by resources                                  |
| [`roomtoken`](internal/pkg/roomtoken/README.md)                         | Room tokens and TURN credentials of calls                               |
| [`runner`](internal/pkg/runner/README.md)                               | Runs the servers until they are asked to stop                           |
| [`saas`](internal/pkg/saas/README.md)                                   | Lets a SaaS, such as your own, sell and manage workspaces               |
| [`settings`](internal/pkg/settings/README.md)                           | Typed, encrypted, cached instance settings                              |
| [`sfu`](internal/pkg/sfu/README.md)                                     | SFU of calls (standalone or embedded)                                   |
| [`storage`](internal/pkg/storage/README.md)                             | Storage backends: local filesystem, S3, Azure Blob                      |
| [`turn`](internal/pkg/turn/README.md)                                   | STUN/TURN server of calls                                               |
| [`users`](internal/pkg/users/README.md)                                 | User management                                                         |
| [`viaapp`](internal/pkg/viaapp/README.md)                               | Marks content written with an AI app                                    |
| [`workhours`](internal/pkg/workhours/README.md)                         | Working days and hours of workspaces                                    |
| [`workspacepurge`](internal/pkg/workspacepurge/README.md)               | Purge of deleted workspaces                                             |
| [`workspaces`](internal/pkg/workspaces/README.md)                       | Workspaces, members and invitations                                     |
| [`workspacesettings`](internal/pkg/workspacesettings/README.md)         | Settings each workspace's admins can change                             |
| [`yamljson`](internal/pkg/yamljson/README.md)                           | YAML to compact JSON in the document's order (pkg/api's OpenAPI JSON)   |

#### REST middlewares

| Package                                                                        | Description                            |
|--------------------------------------------------------------------------------|----------------------------------------|
| [`middlewares/auth`](internal/pkg/rest/middlewares/auth/README.md)             | Session and token validation           |
| [`middlewares/cors`](internal/pkg/rest/middlewares/cors/README.md)             | CORS headers                           |
| [`middlewares/locale`](internal/pkg/rest/middlewares/locale/README.md)         | Locale detection                       |
| [`middlewares/logger`](internal/pkg/rest/middlewares/logger/README.md)         | Request logging                        |
| [`middlewares/ratelimit`](internal/pkg/rest/middlewares/ratelimit/README.md)   | Per-minute rate limits                 |
| [`middlewares/remoteaddr`](internal/pkg/rest/middlewares/remoteaddr/README.md) | Client IP address                      |
| [`middlewares/requestid`](internal/pkg/rest/middlewares/requestid/README.md)   | Request ID generation                  |
| [`middlewares/saas`](internal/pkg/rest/middlewares/saas/README.md)             | Auth of the routes a SaaS calls        |
| [`middlewares/timeout`](internal/pkg/rest/middlewares/timeout/README.md)       | Per-request deadlines                  |
| [`middlewares/workspace`](internal/pkg/rest/middlewares/workspace/README.md)   | Workspace resolution and authorization |

#### REST resources (API endpoints)

| Package                                                                          | Description                                  |
|----------------------------------------------------------------------------------|----------------------------------------------|
| [`resources/calendars`](internal/pkg/rest/resources/calendars/README.md)         | Calendars and events                         |
| [`resources/callnodes`](internal/pkg/rest/resources/callnodes/README.md)         | SFU and TURN servers of calls, and keys      |
| [`resources/callbots`](internal/pkg/rest/resources/callbots/README.md)           | Calls, for the bots of integrations          |
| [`resources/chats`](internal/pkg/rest/resources/chats/README.md)                 | Chats, members and messages                  |
| [`resources/documents`](internal/pkg/rest/resources/documents/README.md)         | Documents base: folders, pages, versions     |
| [`resources/e2ee`](internal/pkg/rest/resources/e2ee/README.md)                   | End-to-end encryption identities             |
| [`resources/exports`](internal/pkg/rest/resources/exports/README.md)             | Data exports (GDPR)                          |
| [`resources/files`](internal/pkg/rest/resources/files/README.md)                 | Uploaded files                               |
| [`resources/guest`](internal/pkg/rest/resources/guest/README.md)                 | What people invited by email open            |
| [`resources/guests`](internal/pkg/rest/resources/guests/README.md)               | Invitations of guests, for admins            |
| [`resources/home`](internal/pkg/rest/resources/home/README.md)                   | Workspace Home and Pulse                     |
| [`resources/integrations`](internal/pkg/rest/resources/integrations/README.md)   | Integrations (admins) and the bots' API      |
| [`resources/licences`](internal/pkg/rest/resources/licences/README.md)           | Third-party packages shipped (public)        |
| [`resources/monitoring`](internal/pkg/rest/resources/monitoring/README.md)       | Health and liveness                          |
| [`resources/notifications`](internal/pkg/rest/resources/notifications/README.md) | Notifications                                |
| [`resources/oauth`](internal/pkg/rest/resources/oauth/README.md)                 | OAuth consent and connected apps             |
| [`resources/plans`](internal/pkg/rest/resources/plans/README.md)                 | Plans                                        |
| [`resources/projects`](internal/pkg/rest/resources/projects/)                    | Projects, boards, tasks, milestones, sprints |
| [`resources/realtime`](internal/pkg/rest/resources/realtime/README.md)           | WebSocket, tickets and presence              |
| [`resources/saas`](internal/pkg/rest/resources/saas/README.md)                   | Endpoints a SaaS calls                       |
| [`resources/sessions`](internal/pkg/rest/resources/sessions/README.md)           | Authentication sessions                      |
| [`resources/settings`](internal/pkg/rest/resources/settings/README.md)           | Instance settings                            |
| [`resources/sfu`](internal/pkg/rest/resources/sfu/README.md)                     | SFU signaling (embedded mode only)           |
| [`resources/storages`](internal/pkg/rest/resources/storages/README.md)           | Storage backends                             |
| [`resources/users`](internal/pkg/rest/resources/users/README.md)                 | Users and password recovery                  |
| [`resources/validations`](internal/pkg/rest/resources/validations/README.md)     | Input validation                             |
| [`resources/workspaces`](internal/pkg/rest/resources/workspaces/README.md)       | Workspaces and members                       |

### [`pkg/`](pkg/)

Apps and integrations import the SDK modules: each is a Go module of its own, tagged with every release (`pkg/<name>/vX.Y.Z`), that imports nothing of the server (`make sdk-lint` checks it). The command line app imports `api`, `e2ee` and `realtime`, and nothing else of this repository.

| SDK module                                 | Description                                                               |
|--------------------------------------------|---------------------------------------------------------------------------|
| [`api`](pkg/api/README.md)                 | Go client of the REST API, generated from the routes                      |
| [`e2ee`](pkg/e2ee/README.md)               | Go client of end-to-end encryption: MLS groups, sealed messages and files |
| [`integration`](pkg/integration/README.md) | Go SDK for integrations                                                   |
| [`realtime`](pkg/realtime/README.md)       | Go client of a member's realtime socket                                   |
| [`saasclient`](pkg/saasclient/README.md)   | Go client of the `/saas` routes, to build a SaaS                          |

The other packages belong to the server's module: importing one requires the whole module. When an app needs one, it moves into an SDK module instead.

| Package                                      | Description                                         |
|----------------------------------------------|-----------------------------------------------------|
| [`config`](pkg/config/README.md)             | Environment variable parsing and validation         |
| [`emoji`](pkg/emoji/README.md)               | Validation of reaction emoji                        |
| [`numbers`](pkg/numbers/)                    | Integer conversions for REST outputs                |
| [`ranks`](pkg/ranks/README.md)               | Fractional ranks to order siblings                  |
| [`slicesteroid`](pkg/slicesteroid/README.md) | Generic slice utilities                             |
| [`slugs`](pkg/slugs/README.md)               | Slugs of workspaces, projects and boards            |
| [`types`](pkg/types/README.md)               | Shared value types (IDV7, NullIDV7, Patch)          |
| [`useragent`](pkg/useragent/README.md)       | Browser and operating system read from a User-Agent |
| [`validators`](pkg/validators/README.md)     | Common validation functions                         |
| [`version`](pkg/version/README.md)           | Application version (set at build time)             |

### Other directories

| Directory                                   | Description                                                                                                                                        |
|---------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------|
| [`db/migrations/`](db/migrations/README.md) | Goose SQL migrations                                                                                                                               |
| [`deployments/`](deployments/)              | Container image (`Dockerfile`), development services (`dev-compose.yaml`) and a Docker Compose [deployment example](deployments/compose/README.md) |
| [`locales/`](locales/README.md)             | Gettext translation files (`.pot`/`.po`)                                                                                                           |
| [`scripts/`](scripts/README.md)             | Development scripts                                                                                                                                |
| [`skills/`](skills/)                        | Guides for AI coding agents (see [`AGENTS.md`](AGENTS.md))                                                                                         |
| [`thirdparty/`](thirdparty/README.md)       | Embedded third-party assets (Swagger UI)                                                                                                           |
| `configs/`                                  | Tool configuration files                                                                                                                           |
| `testhelpers/`                              | Shared test utilities and generated mocks                                                                                                          |

## Integrations

Workspaces add third-party services as [integrations](internal/pkg/integrations/README.md): each joins the workspace as a bot, hears about its changes through signed webhooks or a realtime socket, and acts through the REST API with its own token. Bots can be written in any language; Go bots can use the [`pkg/integration`](pkg/integration/README.md) SDK, which has [example bots](pkg/integration/examples/) and explains how to [develop a bot locally](pkg/integration/README.md#developing-a-bot-locally) against a development server.

## Architecture

The server uses [Uber fx](https://github.com/uber-go/fx) for dependency injection. Each package exposes an `fx.Module` that provides its types, and all modules are composed in [`cmd/server/app`](cmd/server/README.md#modules).

Configuration is read from environment variables via [`config.Parse[T](prefix)`](pkg/config/README.md). Each module defines its own `Config` struct with `env` tags. Settings that admins change at runtime live in the database ([`settings`](internal/pkg/settings/README.md), [`workspacesettings`](internal/pkg/workspacesettings/README.md)).

Database queries are defined as SQL in [`db/repository/`](internal/pkg/db/repository/README.md) and compiled by [sqlc](https://sqlc.dev). Migrations use [Goose](https://github.com/pressly/goose).

Domain events go through the [broker](internal/pkg/broker/README.md)'s transactional outbox, so they are published only once their transaction commits; [realtime](internal/pkg/realtime/README.md) delivers them live to clients over WebSocket.

Translations use gettext with `.pot` templates and `.po` files per locale, managed by the [`xgettext`](cmd/xgettext/README.md) and [`locales-update`](cmd/locales-update/README.md) tools.

## How it's built

On [our technical blog](https://blog.busypeople.app/en/):

- [41,000 lines of OpenAPI that nobody writes](https://blog.busypeople.app/en/openapi-from-the-routes/): the REST API's document, built from the routes;
- [Running a job on only one server at a time](https://blog.busypeople.app/en/one-job-one-server/), with just a Postgres lock;
- [Our server attends every meeting and never pays attention](https://blog.busypeople.app/en/our-own-sfu-with-pion/): the media server of calls, with Pion;
- [We code with AI, and it says so on the label](https://blog.busypeople.app/en/coding-with-ai-agents/): `AGENTS.md`, skills and signed commits.

## License

This project is licensed under the [MIT License](LICENSE.md).

Third-party code keeps its own license:

- assets embedded from [`thirdparty/`](thirdparty/README.md): their license files sit next to them;
- Go modules compiled into the server: `make licenses` collects their license texts, `NOTICE` files and MPL sources into `dist/third_party_licenses/`, which ships with the binaries (`make build` runs it). `make lint` and CI fail on forbidden, restricted (GPL, AGPL) or unknown dependency licenses, and when a package has no license text.

The server lists all of them, with their texts, on [`GET /licences`](internal/pkg/rest/resources/licences/README.md).
