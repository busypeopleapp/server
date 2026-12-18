---
name: go-testing
description: How tests are written in this Go server. Covers external test packages, main_test.go with getInstance, mockery mocks under testhelpers/mocks, pgxmock database expectations, testify, and calling domain handlers directly. Use when writing, fixing or reviewing any *_test.go file, adding a mock, or changing an interface that has generated mocks.
---

# Go testing

## Rules

- Tests MUST use external test packages (`package xxx_test`), never internal (`package xxx`).
- Do NOT use `export_test.go`. Export what needs to be tested directly.
- Functions only used for testing must live in `testhelpers/`, never in production code. If a struct has unexported fields, create a testhelper that builds it through the public API (parsing, constructors).
- Use `testify`: `require` for fatal checks, `assert` for non-fatal.
- Use Go's `new(value)` builtin for pointers to values (`new("hello")`, not a custom `ptr()` helper).

## Layout

- Package test helpers go in `main_test.go`, with `getInstance(t)` returning the instance and a `mocks` struct.
- Test domain handlers directly by calling the handler method (e.g. `d.HandleGetKey(t.Context(), input)`) and asserting on the returned `route.Response` and error.

## Mocks

- mockery generates mocks into `testhelpers/mocks/`, mirroring each interface's package. Regenerate with `make mocks` (also part of `make generate`). Never run `go tool mockery` directly. Mocks are gitignored, never committed.
- Consumer-local interfaces (from a package's `dependencies.go`) get their mocks under that package's mirror dir, so all of a package's dependency mocks live together (e.g. `testhelpers/mocks/internals/settings/{AdminLogs,Broker}.gen.go`). Interfaces of `pkg/` get theirs under `testhelpers/mockspkg/` (e.g. `testhelpers/mockspkg/numbers/`).
- After changing an interface, run `make mocks` before running tests.

## Database mocks (pgxmock)

- Queries are matched by their sqlc name comment: `m.write.ExpectQuery("-- name: SelectDocumentByIDForUpdate")`.
- pgxmock (v6) scans mock rows through pgx's codecs, like a real connection. A `nil` value in a NOT NULL column (e.g. `created_at`, `added_on`) fails with `cannot scan NULL into *time.Time`. Give such columns real values (`time.Now()`).
- An "unmet expectation" for a later query is usually a consequence of an earlier failure in the same test. Fix the first error first.

## Real SQL

Mocks do not run SQL. When what a query does is the point (matching, ordering), `testhelpers.RealDBTx(t, migrations...)` gives a transaction on the database of `BP_TEST_DATABASE_URL` (a development one, migrations applied), rolled back when the test ends; the Up section of the migrations named runs in it first, unless goose applied it already, so a migration not applied yet is covered (`testhelpers.RunMigration(t, tx, name)` runs one after seeding what it migrates, and tells whether it ran). Without the variable the test is skipped: `make test` and CI run only the mocked tests. Seed what the test needs in the transaction and pass it to the method (`tx ...pgx.Tx`); for a method without one, build the instance on `db.NewDB(tx, tx)`, or test its query on `repository.New(tx)`. Name such tests `..._SQL` (see `workspaces/search_members_db_test.go`).

## Running

- All: `make test`. It runs the server's tests through gotestsum (`-vet off -timeout 1m ./...`), then `make sdk-test` for the SDK modules (`pkg/integration`, `pkg/saasclient`), which the root's `./...` leaves out. `JUNIT_FILE` and `SDK_JUNIT_FILE` set where their JUnit reports go (CI sets them; one `report-sdk-<sdk>.xml` per SDK).
- One package: `go test -vet off ./internal/pkg/rest/resources/settings/...`
- One test: `go test -vet off -run Test_Domain_HandleGetKey ./internal/pkg/rest/resources/settings/...`
- With real SQL: `BP_TEST_DATABASE_URL=postgres://... go test -vet off -run _SQL ./...`
