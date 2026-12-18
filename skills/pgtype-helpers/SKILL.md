---
name: pgtype-helpers
description: Helpers for building and reading pgx pgtype values (pgtype.Text, pgtype.Int4, pgtype.Timestamptz, ...) in this Go server. Use whenever code or tests create or convert pgtype values, call sqlc repository queries, or build pgxmock rows.
---

# pgtype helpers

- Use the `internal/pkg/db` helpers instead of writing `pgtype.XXX{...}` structs directly.
- For each covered type: `db.FromXXX(value)`, `db.FromXXXPTR(ptr)`, `db.ToXXXPTR(pgval)`.
- Covered types: `String`, `Bool`, `Date`, `Float4`, `Float8`, `Int2`, `Int4`, `Int8`, `Time` (Timestamptz). `db.ToString(v)` also reads a `pgtype.Text` as a plain string (`""` when NULL).
- `db.FromDictionary(m)` / `db.ToDictionary(v)` convert a `map[string]string` to and from a `pgtype.Hstore` (no PTR variants).
- `db.FromClock(d)` / `db.ToClock(v)` convert a `TIME` column (`pgtype.Time`) to and from a time of day, a `time.Duration` after midnight (`24h` for `24:00`).
- `db.NullString(s)` returns a null `pgtype.Text` when `s` is empty.
- Zero values (`pgtype.Text{}`, `pgtype.Bool{}`, ...) are fine as-is. No helper is needed for them.

```go
params := repository.InsertThingParams{
    Name:  db.FromString(name),
    Limit: db.FromInt4PTR(in.Limit), // nil → NULL
    Note:  db.NullString(in.Note),   // "" → NULL
}
limit := db.ToInt4PTR(row.Limit)    // *int32, nil when NULL
```
