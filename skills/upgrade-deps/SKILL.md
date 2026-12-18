---
name: upgrade-deps
description: How to upgrade Go dependencies in this server safely, including known pins (go-sqlite3 for sqlc, pgxmock in step with pgx) and the checks to run afterwards. Use when asked to update, upgrade or bump dependencies, go.mod or go.sum, or a specific module such as pgx, pgxmock or goose.
---

# Upgrading dependencies

## Steps

1. Upgrade everything, tools included: `go get -u ./... tool`
2. Re-apply the pins below, then `go mod tidy`.
3. Check for major versions: `go get -u` never moves to a new major module path (`/v5` → `/v6`). When a dependency breaks, look for a newer major with `go list -m -versions <module>/vN`.
4. Regenerate and verify:
   ```sh
   make generate && make lint && make test
   go build -o "$(mktemp -d)/" ./cmd/...
   ```
5. Report what changed, what is pinned and why. Commit only when the user asks.

## Known pins

| Module                             | Pinned at      | Why                                                                                                                                                                                                 |
|------------------------------------|----------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `github.com/ncruces/go-sqlite3`    | `v0.32.0`      | The version sqlc requires. From v0.36.0 its embed package is a stub that prints a warning on every sqlc run. `go get -u` moves it; put it back with `go get github.com/ncruces/go-sqlite3@v0.32.0`. |

pgx and pgxmock move together: if pgx adds methods to `pgx.Rows` or `pgx.BatchResults`, test builds fail inside pgxmock with "missing method". Either find a pgxmock version that implements them (a beta included) or keep pgx at the last compatible version, pin it here, and report which you did. pgxmock v6.0.0 covers pgx v5.13.
