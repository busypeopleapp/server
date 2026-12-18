# sqlcheck

Style linter for SQL migration files. Wired into `make sql-lint`.

## Overview

Small Go-only linter (stdlib only, ~330 lines) that enforces this project's migration conventions: keyword case, indentation, column-definition alignment, clause order and constraint placement. Designed for `db/migrations/`; the sqlc query files in `internal/pkg/db/repository/` use a different style and are not in scope.

## Usage

```bash
go run ./cmd/sqlcheck db/migrations
```

Walks each path argument, reads every `.sql` file, and prints findings as `path:line: message` to stderr. Exits `1` if any issue is found, `0` otherwise.

## Checks

| Rule                  | Enforces                                                                                                |
|-----------------------|---------------------------------------------------------------------------------------------------------|
| Indentation           | No tabs in leading whitespace (use 4 spaces)                                                            |
| Keyword case          | SQL keywords, types and built-in functions are UPPERCASE                                                |
| Type alignment        | Column type starts at the same column across a `CREATE TABLE` block                                     |
| `DEFAULT` alignment   | `DEFAULT` clause starts at the same column where present                                                |
| Nullability alignment | `NULL`/`NOT NULL` starts at the same column where present                                               |
| Clause order          | Per column: `NULL`/`NOT NULL` → `DEFAULT` → `CHECK`                                                     |
| Constraint placement  | Top-level constraints must be declared as `ALTER TABLE` / `CREATE INDEX` after the `CREATE TABLE` block |

Quoted identifiers (`"user"`, `"data"`, ...), single-quoted string literals and `--` line comments are stripped before keyword-case checks, so they never trigger false positives.

## Example output

```
db/migrations/20260218014151_create_settings_table.sql:3: keyword "enum" must be uppercase "ENUM"
db/migrations/20260302120815_create_mails_table.sql:13: indent uses tab; use 4 spaces
db/migrations/20260412091555_create_quotas_table.sql:5: clause order: expected NULL/NOT NULL before DEFAULT
db/migrations/20260222090914_create_sessions_table.sql:13: top-level constraint inside CREATE TABLE; move it out to an ALTER TABLE or CREATE INDEX statement
```

## Not in scope

| Concern                  | Handled by                                                |
|--------------------------|-----------------------------------------------------------|
| SQL syntax / type errors | `sqlc compile`                                            |
| Generated-code drift     | `sqlc diff`                                               |
| Query safety vetting     | `sqlc vet`                                                |
| Migration safety (locks) | Not enforced — consider `squawk` if it becomes a need     |
| sqlc query files         | Different style; intentionally not linted by this tool    |

## Integration

Already wired into `make sql-lint`:

```make
sql-lint:
    @go tool sqlc -f configs/sqlc.yaml compile
    @go tool sqlc -f configs/sqlc.yaml diff
    @go tool sqlc -f configs/sqlc.yaml vet
    @go run ./cmd/sqlcheck db/migrations
```

## Extending

All checks live in [`main.go`](main.go). New rules typically fit one of these patterns:

- **Per-line check** — add a `checkX(path, src) []issue` function and call it from `lint()`.
- **`CREATE TABLE`-body check** — extend the iteration in `checkAlignment` (or split it out) and emit issues from there.
- **Per-column-def check** — add a field to `colDef`, populate it in `parseColDef`, then emit issues in a dedicated function called from the `flush` closure.

The keyword set is defined inline at the top of `main.go`.
