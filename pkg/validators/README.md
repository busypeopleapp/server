# validators

Common validation functions.

## Functions

### IsIPOrResolvableHost

```go
func IsIPOrResolvableHost(ctx context.Context, value any) error
```

Validates that `value` (must be a `string`) is either:

1. A valid IPv4 address (e.g. `192.168.1.1`)
2. A valid IPv6 address, including bracketed literals (e.g. `::1`, `[::1]`)
3. A hostname that resolves to at least one IP via DNS

The provided context controls DNS lookup timeouts and cancellation.

### Errors

Returns an error when:

| Condition             | Message                                       |
|-----------------------|-----------------------------------------------|
| Value is not a string | `invalid hostname: not string but a <type>`   |
| DNS lookup fails      | `failed to lookup: <underlying error>`        |
| No DNS records found  | `invalid hostname: does not resolve`          |
