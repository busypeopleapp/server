# funclayout

A `go/analysis`-based linter that enforces function layout rules in Go source files.

## Rules

1. **main() first** — `main()` must be the first function in the file (when present).
2. **Exported before unexported** — exported package-level functions must be declared before unexported ones.
3. **init() last** — `init()` must be the last function in the file (when present).

Struct methods are **not** checked — use the `funcorder` golangci-lint linter for that.

Test files (`*_test.go`) and generated files (a `Code generated ... DO NOT EDIT.` comment, such as the Go client of `pkg/api`) are excluded.

## Usage

```bash
go vet -vettool=$(go tool -n analysis/funclayout) ./...
```

Or via the Makefile:

```bash
make go-lint
```

## Examples

Valid:

```go
func main() {}

func ExportedA() {}

func ExportedB() {}

func unexported() {}

func init() {}
```

Invalid:

```go
func ExportedA() {}

func main() {}          // main() is not first

func init() {}          // init() is not last

func unexported() {}

func Exported() {}      // exported after unexported
```
