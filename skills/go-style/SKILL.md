---
name: go-style
description: Small Go writing rules of this server that make lint does not enforce, starting with taking pointers to values with new(expr) instead of helper functions, and writing to a strings.Builder without concatenating. Use when writing or reviewing Go code that needs a pointer to a value (optional fields, event or JSON data, params structs) or a copy of a loop or struct value, or that builds text with a strings.Builder or bytes.Buffer.
---

# Go style

## Pointers to values: `new(expr)`

Take a pointer to a value with `new(expr)` (Go 1.26), inline. Never write a helper such as `idRef(id) *types.IDV7`, `ptr[T](v) *T` or `toPtr(...)`, and never declare a temporary variable just to take its address.

```go
data := eventData{ID: new(t.ID), Sprint: new(closing)}  // good

id := t.ID                                                // bad: temporary variable
data := eventData{ID: &id}

func idRef(id types.IDV7) *types.IDV7 { return &id }      // bad: helper
```

Helpers that do more than take an address stay fine, e.g. converting a `types.NullIDV7` to `nil` or a pointer, or the `db.ToXXXPTR` helpers (see the `pgtype-helpers` skill).

## Builders: no concatenation inside `WriteString`

Never concatenate inside `WriteString` (gopls reports it as `writestringdefault`, "inefficient string concatenation"): the concatenation allocates a string the builder then copies. Write each part, with a package's `writeAll(b, parts...)` helper when there are several (`documents` and `docexport` have one), or `fmt.Fprintf` for formatting.

```go
writeAll(b, "<em>", html.EscapeString(quote), "</em>")   // good
b.WriteString("<em>" + html.EscapeString(quote) + "</em>") // bad
```

Concatenating constants only (`htmlStyle + "</style>"` where both are constants) is fine: the compiler folds it.
