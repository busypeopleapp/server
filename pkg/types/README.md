# types

Shared value types used across the server. The package belongs to the server's module: apps and integrations use the SDK modules' own types instead (`pkg/api` gives IDs as `uuid.UUID`).

## Types

### IDV7

A strictly validated RFC 9562 UUID v7. Rejects any UUID that is not version 7 or not RFC 9562 variant.

| Constructor        | Description                            |
|--------------------|----------------------------------------|
| `NewIDV7`          | Parse from string                      |
| `NewIDV7Random`    | Generate a new random UUID v7          |
| `NewIDV7FromUUID`  | Wrap a `google/uuid.UUID` (validated)  |

Implements: `fmt.Stringer`, `json.Marshaler`, `json.Unmarshaler`, `driver.Valuer`, `sql.Scanner`.

| Method   | Description                          |
|----------|--------------------------------------|
| `Zero`   | Returns true if the UUID is nil      |
| `String` | Returns the string representation    |
| `Equal`  | Compares two IDV7 values             |

### NullIDV7

A nullable wrapper around `IDV7`. The `Valid` field indicates whether the value is set.

| Constructor                    | Description                                |
|--------------------------------|--------------------------------------------|
| `NewNullIDV7`                  | From `*string` (nil/empty → invalid)       |
| `NewNullIDV7Random`            | Generate a new random valid NullIDV7       |
| `NewNullIDV7FromIDV7`          | From `*IDV7` (nil/zero → invalid)          |
| `NewNullIDV7FromOptionalIDV7`  | From `[]IDV7` (empty → invalid, uses [0])  |
| `NewNullIDV7FromUUID`          | From `*uuid.UUID` (nil/Nil → invalid)      |
| `NewNullIDV7FromNullUUID`      | From `uuid.NullUUID`                       |

Implements: `fmt.Stringer`, `json.Marshaler`, `json.Unmarshaler`, `driver.Valuer`, `sql.Scanner`.

JSON marshals to the UUID string when valid, `null` otherwise.

### Patch

`Patch[T]` is a field of a partial-update (PATCH) payload that tells apart the three states JSON can express:

| JSON       | `Set`   | `Value`      | Meaning         |
|------------|---------|--------------|-----------------|
| key absent | `false` | `nil`        | Leave unchanged |
| `null`     | `true`  | `nil`        | Clear the field |
| a value    | `true`  | points to it | Set the field   |

| Method  | Description                                                        |
|---------|--------------------------------------------------------------------|
| `Clear` | Reports whether the patch clears the field (`Set` and nil `Value`) |

Implements: `json.Unmarshaler`. encoding/json only calls it when the key is present, which is what separates an absent key from an explicit `null`. The REST OpenAPI generator describes a `Patch[T]` field as a nullable `T`.

