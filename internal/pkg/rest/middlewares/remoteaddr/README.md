# middlewares/remoteaddr

HTTP middleware that resolves the client IP address of a request and stores it in the context. It trusts `X-Forwarded-For` only from the configured reverse proxies.

## Overview

Behind a reverse proxy, the connection comes from the proxy, which passes the client's address in `X-Forwarded-For`. Any client can send that header too. Trusting it from anyone would let a client choose the address the server records, and bypass the per-address rate limits with a new address on every request. So the header is read only when the connection comes from a **trusted proxy**.

The resolved address is used by:

| Consumer                                        | Use                                        |
|-------------------------------------------------|--------------------------------------------|
| [`ratelimit`](../ratelimit/README.md)           | Identifies anonymous clients               |
| [`logger`](../logger/README.md)                 | `remote-address` of the request log        |
| `sessions`, `users` (activation), `guest`       | IP and location of the device of a session |
| [`adminlogs`](../../../adminlogs/README.md)     | `ip_address` of the audit trail            |
| [`oauthserver`](../../../oauthserver/README.md) | Client registrations per address and hour  |
| [`sfu`](../../../sfu/README.md)                 | Socket upgrades per address and minute     |

## Resolution

```
request
  └─ connection address in a trusted proxy range?
       ├─ no  → client = connection address (X-Forwarded-For ignored)
       └─ yes → walk X-Forwarded-For from the right:
                  ├─ entry not trusted        → client = that entry
                  ├─ entry trusted, more left → next entry
                  ├─ entry unparsable         → client = the last trusted hop
                  └─ all trusted              → client = the leftmost entry
```

- From the **right**: each trusted proxy appends the address it saw, so the first entry from the right that is not a trusted proxy is the client. The leftmost entry is the one a client can forge.
- Several `X-Forwarded-For` lines are read as one list, in order.
- IPv4-mapped IPv6 addresses (`::ffff:a.b.c.d`) are unmapped, and zones dropped, before matching.
- `X-Real-IP` and `Forwarded` (RFC 7239) are not read.
- If no address parses, a zero `net.IPAddr` is stored.

A request whose context already holds an address keeps it: the embedded SFU, served by the API server, uses the address the API server resolved.

## Trusted proxies

`Proxies` are IP ranges, read from an environment variable as comma-separated IPs or CIDRs, IPv4 or IPv6. A bare IP is a `/32` or `/128` range. An invalid entry fails the start, with the entry named.

| Env var                | Server                                           | Example                      |
|------------------------|--------------------------------------------------|------------------------------|
| `REST_TRUSTED_PROXIES` | API server (`cmd/server`), embedded SFU included | `172.30.0.0/24,fd00:30::/64` |
| `SFU_TRUSTED_PROXIES`  | Standalone SFU (`cmd/sfu`)                       | `10.244.0.0/16`              |

**Empty by default**: `X-Forwarded-For` is never trusted, and the connection address is the client. A server behind a reverse proxy must list the proxy, or it sees the proxy's address for every client, and all of them share one rate limit bucket.

List only addresses that clients cannot reach the server from: a client inside a trusted range can forge the header again. Typical values:

| Deployment                     | Value                                                                   |
|--------------------------------|-------------------------------------------------------------------------|
| Docker Compose, proxy in front | The subnet of the network the proxy and the server share                |
| Kubernetes, ingress controller | The pod CIDR, or the ingress controller pods' range when it has its own |

## Warning

When a request carries `X-Forwarded-For` from an address that is not a trusted proxy, a warning is logged with the `address` and the `setting` to change: once per address, for the first `MaxWarnedAddresses` (16) addresses. It points to a missing or wrong setting behind a proxy, or to a client sending the header itself.

## API

| Name                  | Description                                                                                   |
|-----------------------|-----------------------------------------------------------------------------------------------|
| `New`                 | Creates a `Resolver` from the trusted proxies, the setting's name (for the warning), a logger |
| `Resolver.Middleware` | Stores the client address in the request context                                              |
| `Get`                 | Returns the stored address; a zero `net.IPAddr` when there is none                            |
| `Proxies`             | Trusted proxy ranges; `UnmarshalText` parses the environment variable, `Contains` matches     |
| `Header`              | `X-Forwarded-For`                                                                             |
