# yamljson

Converts a YAML document to compact JSON, keeping the order of every mapping's keys, which decoding into Go maps loses. [`cmd/specs`](../../../cmd/specs/README.md) writes [`pkg/api`](../../../pkg/api/README.md)'s OpenAPI document with it as `openapi.json`, next to `openapi.yaml`: clients list routes and fields in the document's order.

## Usage

```go
data, err := yamljson.Convert(doc) // {"openapi":"3.0.3","info":{...},"paths":{...}}
```

## Rules

| YAML                                           | JSON                                                                                     |
|------------------------------------------------|------------------------------------------------------------------------------------------|
| A mapping                                      | An object, its keys in the document's order                                              |
| A mapping key, whatever its type (`200:`)      | A string (`"200"`)                                                                       |
| A sequence                                     | An array                                                                                 |
| A quoted scalar (`"200"`), or any other string | A string, escaped for JSON only (`<`, `>`, `&` kept)                                     |
| An integer, a float                            | A number: decimal digits as written, whatever their size; other bases (`0x1F`) converted |
| `true`, `false`; `null`, `~`, nothing          | `true`, `false`; `null`                                                                  |
| An alias (`*anchor`)                           | Its anchor's value, expanded                                                             |

Scalars follow YAML 1.2, as OpenAPI 3 does: `12:00` is a string, `yes` a string. A merge key (`<<`), a mapping key that is not a scalar, a float that is not finite (`.inf`, `.nan`) and an integer in another base past 64 bits have no JSON form: `ErrUnsupported`.

## Dependencies

| Dependency                                              | Description                           |
|---------------------------------------------------------|---------------------------------------|
| [`go.yaml.in/yaml/v3`](https://github.com/yaml/go-yaml) | Reads the document as nodes, in order |
