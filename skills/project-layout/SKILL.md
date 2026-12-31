---
name: project-layout
description: Map of the packages and directories in this Go server (db, repository, rest, broker, cachestore, i18n, settings, auth, middlewares, resources, pkg/, migrations, configs, testhelpers). Use when looking for where something lives, deciding where new code belongs, or getting oriented in the codebase.
---

# Project layout

- `internal/pkg/`: core server packages, not importable from outside.
  - `db/`: PostgreSQL connections with a read/write split via `pgxpool`. `db.Handler` exposes `.Read()` and `.Write()` drivers, each with `.GetConn()` (raw querier) and `.GetRepository()` (sqlc-generated typed queries).
  - `db/repository/`: sqlc-generated code. Queries live as `.sql` files here; `make generate` produces the Go code, which is gitignored.
  - `rest/`: HTTP server on `gorilla/mux`, with typed route registration via generics (`AddRoute`, `AddNoOutputRoute`).
  - `rest/route/`: route option types (`Options`, `Response`, handler type aliases).
  - `rest/resterrors/`: error types generated with go-enum. `ErrorType` maps to HTTP statuses and translatable messages.
  - `rest/middlewares/`: `auth`, `cors`, `locale`, `logger`, `ratelimit`, `remoteaddr`, `requestid`, `saas`, `timeout`, `workspace`.
  - `rest/resources/`: resource handlers, each registering REST routes (see the `rest-resource` skill).
  - `rest/viaapprest/`: the outputs and inputs resources (and the MCP server) share about content written through an app (`internal/pkg/viaapp`).
  - `rest/labelsrest/`: what resources share about labels (`internal/pkg/labels`): category, value and item label outputs, reading labels and label filters from inputs, and their REST errors.
  - `rest/guestsrest/`: what resources share about people invited from outside the workspace (`internal/pkg/guests`): the invitation output and their REST errors.
  - `rest/callsrest/`: what the resources serving calls share (chats and calendars for members, guest for people from outside): the call, its participants and the access to the SFU.
  - `rest/statusesrest/`: what resources share about task statuses (a project's or a project group's): the status output, the bodies creating and updating one, and their REST errors.
  - `broker/`: AMQP 1.0 message broker (RabbitMQ) with the outbox pattern.
  - `cachestore/`: Redis cache layer.
  - `i18n/`: gettext internationalization (catalogs in `locales/`, locale definitions in `locale.*.go`).
  - `settings/`: typed application settings stored in the DB with a cache (bool, string, int, float, duration, time, IDV7). Sensitive values are encrypted.
  - `auth/`: authentication (JWT via `golang-jwt`).
  - The other domain packages (`users`, `workspaces`, `projects`, `chats`, `realtime`, `geoip`, `integrations`, ...) are listed with a line each in the root [`README.md`](../../README.md); each has its own README.
- `pkg/`: the SDK modules below, and packages of the server's module, which apps and integrations do not import (importing one requires the whole module; one an app needs moves into an SDK module): `config` (env parsing and validation), `types` (`IDV7`/`NullIDV7`, `Patch`), `slugs` (slug generation and validation shared by workspaces, projects and boards), `emoji` (reaction emoji validation), `numbers` (integer conversions for REST outputs), `ranks` (fractional ranks to order siblings), `useragent` (browser and OS from a User-Agent), `slicesteroid`, `validators`, `version`.
  - `integration/`: the integrations' Go SDK, a separate Go module versioned with the server (its own `go.mod`, tags `pkg/integration/vX.Y.Z`) that imports nothing of the server; the root's `./...` leaves it out, so `make sdk-lint` and `make sdk-test` (part of `make lint` and `make test`) check it. Its `integrationtest` package fakes the server's endpoints.
  - `saasclient/`: the Go client of the `/saas` routes, to build a SaaS, a separate Go module versioned with the server too (tags `pkg/saasclient/vX.Y.Z`, standard library only), checked by the same targets.
  - `api/`: the Go client of the REST API, generated from the routes and committed, a separate Go module versioned with the server (tags `pkg/api/vX.Y.Z`).
  - `e2ee/`: the Go client of end-to-end encryption (MLS through `github.com/thomas-vilte/mls-go`, sealed messages and files, backups, device links, safety codes), a separate Go module versioned with the server (tags `pkg/e2ee/vX.Y.Z`); its `testdata` holds the test vectors shared with the web.
  - `realtime/`: the Go client of a member's realtime socket (tickets, reconnection, catch-up on reconnect, watched chats), a separate Go module versioned with the server (tags `pkg/realtime/vX.Y.Z`), used by the command line app, which imports `api`, `e2ee` and `realtime` and nothing else of this repository.
  - A new SDK module goes in `SDK_DIRS` (Makefile) and `SDKS` (`.github/workflows/release.yml`). The SDKs import only the standard library, third-party modules and each other, never the root module's packages: `make sdk-lint` checks it with `scripts/check_sdk_imports`.
- `db/migrations/`: Goose SQL migrations. Apply with `make db-migrate` (needs `configs/goose.env`).
- `cmd/`: the binaries: `server`, `sfu` and `turn` (released), `seed`, the code generator behind `bptool` (`inputs`), the lint and i18n tools (`analysis`, `sqlcheck`, `xgettext`, `locales-update`) and the git hooks (`githooks`).
- `configs/`: tool configuration (golangci, sqlc, mockery, goose, git-chglog and its changelog template) ; the CI workflows are in `.github/workflows/`.
- `testhelpers/`: shared test utilities and generated mocks (gitignored).
- `locales/`: gettext catalogs.
