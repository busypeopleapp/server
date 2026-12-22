---
name: db-migrations
description: How database migrations are added and written in this Go server, with goose. Always create a migration with ./scripts/add_migration (never by hand-naming a file), then fill its Up and Down sections in the SQL style that make lint checks. Use when adding or changing a table, column, index, constraint or enum, writing a file under db/migrations/, or when a change needs a schema change.
---

# Database migrations

Migrations are goose SQL files in `db/migrations/`. See [`db/migrations/README.md`](../../db/migrations/README.md).

## Creating one

- **Always** create the file with the script, from the repository root:

  ```bash
  ./scripts/add_migration "add via app columns"
  # creates: db/migrations/20261203133633_add_via_app_columns.sql
  ```

  The script names the file with the current UTC timestamp and the slugified name, so the migration sorts after every existing one. Never write or rename a migration file by hand, and never pick its timestamp: a guessed one can sort before migrations already applied, or after ones added later.
- The script creates a placeholder (`SELECT 'up SQL query';`). Replace all of it.
- Never edit a migration that is already merged on `next`: add a new one (staging may have run it already).

## Writing one

- Both sections are required: `-- +goose Up` and `-- +goose Down`. The Down section undoes the Up section (`DROP ... IF EXISTS`, in reverse order).
- Wrap several statements, functions and triggers in `-- +goose StatementBegin` / `-- +goose StatementEnd`.
- Explain why at the top of the Up section in a `--` comment when the change is not obvious.
- Style, checked by `make lint` ("Checking SQL migration style", `cmd/sqlcheck`):
  - Indent with 4 spaces, never tabs.
  - Reserved keywords, types and built-in functions are uppercase.
  - In `CREATE TABLE`, the column types, `NULL`/`NOT NULL` and `DEFAULT` clauses are aligned, in the order name, type, NULL/NOT NULL, DEFAULT, CHECK.
  - No constraints inside `CREATE TABLE` (`CONSTRAINT`, `PRIMARY KEY`, `FOREIGN KEY`, `UNIQUE`, standalone `CHECK`): add them after it with `ALTER TABLE ... ADD CONSTRAINT` and `CREATE INDEX`.
- Ids are `UUID` (`DEFAULT uuidv7()`). Foreign keys say `ON UPDATE CASCADE` and their `ON DELETE` behavior explicitly.

## After writing one

1. Update the queries in `internal/pkg/db/repository/*.sql`, then run `make generate` (sqlc).
2. New table columns change the shape of `SELECT *`, `t.*` and `RETURNING *` rows: tests that mock those rows with pgxmock need the new columns in their column lists and values (see the `go-testing` skill). Columns are appended at the end of the table's columns.
3. Run `make lint` (SQL lint and migration style) and `make test`.
4. Do not apply the migration to a database yourself unless asked: `make db-migrate` needs `configs/goose.env`, which holds secrets and must not be printed.
