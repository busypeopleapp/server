# AGENTS.md

Guidance for AI coding agents working in this repository. The rules below always apply. Topic details live in skills under [`skills/`](skills/) (exposed to Claude Code through the `.claude/skills` symlink); read the matching skill before working on that topic.

## Commands

| Task                | Command                                                                                         |
|---------------------|-------------------------------------------------------------------------------------------------|
| Dependencies        | `make deps`                                                                                     |
| Code generation     | `make generate` (sqlc, go generate through `scripts/bptool`, formatting, mocks)                 |
| Mocks               | `make mocks` (mocks only; never run `go tool mockery` directly)                                 |
| Build               | `make build`                                                                                    |
| Lint                | `make lint` (SQL lint, go lint with formatting, custom vet tools, then license check)           |
| Test                | `make test`, or `go test -vet off [-run TestName] ./path/to/pkg/...`                            |
| Check `cmd/` builds | `go build ./cmd/...` (only compiles: Go writes no binary for several packages; no `-o`)         |
| Translations        | `make i18n-update`                                                                              |
| New migration       | `./scripts/add_migration "<name>"` (never name the file by hand; see the `db-migrations` skill) |
| DB migrations       | `make db-migrate` (needs `configs/goose.env`)                                                   |
| Full setup          | `make prepare`                                                                                  |

## Always-on rules

- **Workflow:** never commit or push on `main` or `next`; the hooks and GitHub refuse it. Work on a branch, push it (to your fork, unless you are a maintainer), open a pull request to `next` of `busypeopleapp/server` (the default branch, which gathers the next release; `main` only holds released code and takes hotfix pull requests from maintainers). Its checks (generate, lint, test) must pass and a maintainer must approve it before merging. Never edit `CHANGELOG.md`: a workflow regenerates it after each merge. Never create a tag: releases are made by the BusyPeople staff (see `CONTRIBUTING.md`).
- **AI disclosure:** every commit you write ends with your `Co-Authored-By:` trailer, and every pull request description you write follows `.github/pull_request_template.md`, all its sections filled in, "AI assistance" included (`gh pr create` skips the template: pass it filled in with `--body-file`). Never remove a trailer or present your work as purely human (see the `ai-contributions` skill).
- **Generated files:** never edit or commit `*.gen.go`, `*.sql.go`, `*.enum.go` or `*.pb.go`. They are gitignored; `make generate` rebuilds them all, mocks included. Run it after cloning and after pulling changes to SQL, inputs, enums or interfaces. The pre-commit hook and `make lint` reject them. The one exception is the Go client of `pkg/api` (`openapi.yaml`, `client.gen.go`): it is committed, since `go get` runs no generator. Never edit it by hand: `make api-client` (run by `make generate`) rewrites it, and commit it with the route change; `make lint` fails when it does not match the routes.
- **Tests:** always external test packages (`package xxx_test`), never `export_test.go`, and test-only code only in `testhelpers/`.
- **i18n:** `i18n.Locale` methods (`Get`, `GetC`, `GetN`, `GetD`, ...) only ever receive static string literals, never variables or constants. xgettext extracts them statically.
- **Declaration order:** in each Go file, exported declarations come before unexported ones (e.g. `newConfig`, `registerHooks` go after `New`). `make lint` enforces this in its "custom vet tools" step; plain golangci-lint does not.
- **SDK modules:** `pkg/integration`, `pkg/saasclient`, `pkg/api`, `pkg/e2ee` and `pkg/realtime` are Go modules of their own (`SDK_DIRS` in the Makefile), imported by apps (bp, desktop) and integrations without the server. They import only the standard library, third-party modules and each other, never another package of `busypeople.tech/server`; move what they need into one of them instead. `make lint` checks it (`scripts/check_sdk_imports`).
- **No `reflect`:** avoid the `reflect` package whenever a typed alternative exists (a type switch, an explicit comparison). It is slow and unsafe. testify in tests is fine.
- **Interfaces:** declared where they are consumed, in the consumer's `dependencies.go`. Constructors return concrete types.
- **Constructors:** `New` is pure and positional: no env parsing, lifecycle registration or panics. Side effects go in fx glue.
- **pgtype:** build values with the `internal/pkg/db` helpers (`db.FromXXX`, `db.FromXXXPTR`, `db.ToXXXPTR`, `db.NullString`), not `pgtype.XXX{...}` literals.
- **Before finishing:** run `make lint` and `make test`, and update the package README when behavior it documents changes.

## Skills

| Skill                                                  | Read it when                                                                                                  |
|--------------------------------------------------------|---------------------------------------------------------------------------------------------------------------|
| [`go-testing`](skills/go-testing/SKILL.md)             | Writing or fixing tests, mocks or pgxmock expectations                                                        |
| [`fx-modules`](skills/fx-modules/SKILL.md)             | Creating a package, wiring dependencies, editing `module.go`                                                  |
| [`rest-resource`](skills/rest-resource/SKILL.md)       | Adding or changing endpoints, inputs, outputs or REST errors                                                  |
| [`i18n`](skills/i18n/SKILL.md)                         | Adding translatable strings or updating `locales/`                                                            |
| [`pgtype-helpers`](skills/pgtype-helpers/SKILL.md)     | Building or reading pgtype values                                                                             |
| [`db-migrations`](skills/db-migrations/SKILL.md)       | Adding a migration (always with `./scripts/add_migration`) or changing the schema                             |
| [`config`](skills/config/SKILL.md)                     | Adding env vars or changing a module's `config.go`                                                            |
| [`package-readme`](skills/package-readme/SKILL.md)     | Creating or updating a package README                                                                         |
| [`project-layout`](skills/project-layout/SKILL.md)     | Finding where code lives or where new code belongs                                                            |
| [`upgrade-deps`](skills/upgrade-deps/SKILL.md)         | Updating Go dependencies                                                                                      |
| [`go-style`](skills/go-style/SKILL.md)                 | Writing Go that needs a pointer to a value (use `new(expr)`) or writes to a builder (no `WriteString(a + b)`) |
| [`ai-contributions`](skills/ai-contributions/SKILL.md) | Committing, or opening or describing a pull request                                                           |
| [`docs-links`](skills/docs-links/SKILL.md)             | Adding a mail, or adding or changing a link to the documentation site                                         |
| [`next-branch`](skills/next-branch/SKILL.md)           | Starting a branch or a hotfix, or requiring our other packages                                                |
