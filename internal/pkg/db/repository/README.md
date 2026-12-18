# repository

sqlc-generated typed database queries.

## Overview

This package contains SQL queries and their sqlc-generated Go code. All `.sql` files define named queries that `sqlc` compiles into type-safe Go methods on the `Queries` struct. **Do not edit generated files** (`*.gen.go`, `*.sql.go`) — run `make generate` to regenerate them. They are gitignored and never committed.

## Structure

| File pattern    | Description                                                          |
|-----------------|----------------------------------------------------------------------|
| `*.sql`         | SQL query definitions (source of truth)                              |
| `*.sql.go`      | sqlc-generated Go methods (one per `.sql` file)                      |
| `models.gen.go` | sqlc-generated model structs and enums                               |
| `querier.gen.go`| sqlc-generated `Querier` interface                                   |
| `db.gen.go`     | sqlc-generated `Queries` struct and `DBTX` interface                 |
| `TXQuerier.go`  | Hand-written `TXQuerier` interface (extends `Querier` with `WithTx`) |
| `tx.go`         | `QWithOptionalTX` helper for optional transaction wrapping           |
| `locale.go`     | Custom JSON marshaling for the `Locale` enum                         |

## Interfaces

| Interface    | Description                                                |
|--------------|------------------------------------------------------------|
| `DBTX`       | Low-level DB connection (`Exec`, `Query`, `QueryRow`)      |
| `Querier`    | All sqlc-generated query methods                           |
| `TXQuerier`  | `Querier` + `WithTx(pgx.Tx)` for transaction support       |

## Transaction helper

```go
// Use the write repository, optionally within a transaction.
repo := repository.QWithOptionalTX(db.Write().GetRepository(), tx)
```

`QWithOptionalTX` returns the querier bound to the given transaction if one is provided, otherwise returns the querier as-is. This allows functions to work both inside and outside transactions.

## Adding queries

1. Write your SQL in the appropriate `.sql` file (or create a new one)
2. Use sqlc annotations: `-- name: QueryName :one`, `:many`, `:exec`, `:execrows`
3. Run `make generate` to regenerate Go code
