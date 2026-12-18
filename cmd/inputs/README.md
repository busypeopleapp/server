# inputs

Code generator for REST API route input parsers.

## What it does

Analyzes route registration calls (`AddRoute`, `AddNoOutputRoute`) and generates `.gen.go` files that:

- Decode JSON request bodies.
- Parse query, header, and path parameters from struct tags.
- Apply transforms (`lowercase`, `trimSpaces`).
- Run struct validation.
- Handle authentication and permission checks from embedded auth structs.
- Register response headers for CORS.

The input type comes from an explicit type parameter (`rest.AddRoute[Input](...)`), a handler func literal, or a handler function or method declared in the package. A handler wrapped in a call (`gate(r, r.HandleX)`) is resolved from the call's last argument.

## Usage

Add a `go:generate` directive in the route file:

```go
//go:generate bptool inputs -in $GOFILE
```

Then run:

```bash
make generate
```

The generated `.gen.go` files are gitignored and never committed. The `testdata/*.gen.go.golden` fixtures are tracked.

## Supported struct tags

| Tag                                | Description                                                                                          |
|------------------------------------|------------------------------------------------------------------------------------------------------|
| `query:"name"`                     | Binds a query parameter                                                                              |
| `header:"Name"`                    | Binds a request header                                                                               |
| `path:"name"`                      | Binds a path parameter                                                                               |
| `transform:"lowercase,trimSpaces"` | Applies transforms before validation                                                                 |
| `default:"value"`                  | Value used when the parameter is absent, parsed like a sent value (`default:"3"` on an `int32` is 3) |

## Supported types

### Scalar

`string`, `bool`, `int8`–`int64`, `uint8`–`uint64`, `float32`, `float64`, `types.IDV7`, `types.NullIDV7`, `time.Time`.

Pointer types: `*bool` and `*time.Time` are supported to express optional/tri-state query params (absent ⇒ `nil`). `time.Time` / `*time.Time` values are parsed as RFC3339. Other pointer scalars are intentionally unsupported — use the matching `Null*` type instead.

### Slices

Slice types are supported for `query` parameters. Values use repeated query parameters (`?tags=foo&tags=bar&tags=baz`), which is the OpenAPI default (`style: form`, `explode: true`).

- `[]string` — assigned directly.
- `[]T` for any supported scalar `T` — each element is parsed individually. Errors include the index (e.g. `field IDs[2]: ...`).

```go
type Input struct {
    Tags []string     `query:"tags"`
    IDs  []types.IDV7 `query:"ids"`
}
```
