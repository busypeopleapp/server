# precommit

Git `pre-commit` hook that runs required linters based on which files are staged.

## Checks

1. **Branch** — refuses commits on `main` and `next`: every change goes through a pull request.
2. **Generated files** — rejects any added, copied, modified or renamed file ending in `.gen.go`, `.sql.go`, `.enum.go` or `.pb.go`. These files are gitignored and rebuilt by `make generate`; this catches a `git add -f`. Removing one from the index is allowed. The Go client of `pkg/api` (`pkg/api/client.gen.go`) is the exception: it is committed, since `go get` runs no generator. `make lint` runs the same check (`check-generated`) on tracked files, for commits made with `--no-verify`.
3. **Forbidden files** — prevents committing files that only automated tools may change: `CHANGELOG.md`, which the main pipeline regenerates after each merge.
4. **Selective linting** — determines which linters to run based on changed file paths and runs them via `make`.

## Linter mapping

| Glob pattern                          | Linter target   |
|---------------------------------------|-----------------|
| `cmd/**`                              | `go-lint`       |
| `go.mod`, `go.sum`                    | `license-check` |
| `internal/**`                         | `go-lint`       |
| `pkg/**`                              | `go-lint`       |
| `pkg/integration/**`                  | `sdk-lint`      |
| `pkg/api/**`                          | `sdk-lint`      |
| `internal/pkg/db/repository/**/*.sql` | `sql-lint`      |

Linters are run in parallel using `make -j`. golangci-lint never runs twice at once: `go-lint` and `sdk-lint` wait for each other (`allow-serial-runners` in `configs/golangci.yaml`).

## Installation

```bash
make install-hooks
```

This sets `core.hooksPath` to `.git-templates/hooks`, so git runs the hooks from the repository and changes to them apply without reinstalling.

The same directory holds a `pre-push` shell hook that refuses pushes to `main` and `next`. GitHub protects them as well; the hook only fails earlier.
