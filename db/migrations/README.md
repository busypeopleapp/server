# migrations

PostgreSQL database migrations managed with [Goose](https://github.com/pressly/goose).

## Creating a migration

```bash
./scripts/add_migration <name>
```

The name is slugified automatically. This creates a new timestamped `.sql` file in `db/migrations/` with `-- +goose Up` and `-- +goose Down` sections.

Example:

```bash
./scripts/add_migration "create accounts table"
# creates: db/migrations/20260307120000_create-accounts-table.sql
```

## Writing migrations

Each migration file must contain both an **Up** (apply) and **Down** (rollback) section:

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE accounts (
    id UUID PRIMARY KEY DEFAULT uuidv7()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS accounts;
-- +goose StatementEnd
```

Use `-- +goose StatementBegin` / `-- +goose StatementEnd` around multi-statement blocks (functions, triggers, or multiple DDL statements).

## Running migrations

| Command           | Description                      |
|-------------------|----------------------------------|
| `make db-migrate` | Apply all pending migrations     |
| `make db-next`    | Apply the next single migration  |
| `make db-prev`    | Roll back the last migration     |
| `make db-reset`   | Roll back all migrations to zero |

These commands require the `GOOSE_DBSTRING` environment variable, loaded from `configs/goose.env`.

This file is **gitignored** — copy the example to get started:

```bash
cp configs/goose.env.dist configs/goose.env
```

Then edit `configs/goose.env` with your local database connection string.

The server binary embeds the migrations (`embed.go`): `server migrate` applies the pending ones to `DB_WRITE_DSN`, without goose nor these files. See [`migrate`](../../internal/pkg/migrate/README.md).

## Documentation

See the [Goose documentation](https://pressly.github.io/goose/) for the full reference on migration syntax, Go migrations, and advanced usage.
