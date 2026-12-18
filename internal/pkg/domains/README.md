# domains

The domains a workspace proves it owns with a DNS TXT record. A verified domain lets the workspace's own identity providers ([connections](../connections/README.md): OpenID Connect, SAML and LDAP) sign in the emails of that domain, and only those: a connection can never take over an account of another domain.

## Overview

A workspace admin adds a domain ([`POST /workspaces/domains`](../rest/resources/workspaces/README.md#domains)): it is pending, with a random token. They add a TXT record to the domain's DNS, then ask for the check:

| Record | Value                               |
|--------|-------------------------------------|
| Name   | `_busypeople-verification.<domain>` |
| Type   | `TXT`                               |
| Value  | `busypeople-verification=<token>`   |

When the record holds the value, the domain is verified. A domain is verified for one workspace at most (a partial unique index on verified domains): another workspace can add it, but verifying it is `ErrDomainTaken` while the first one keeps it. Domains match exactly: verifying `example.com` does not cover `eu.example.com`. They are stored lowercase, in ASCII (IDN as punycode), as [allowed email domains](../workspacesettings/README.md#sign-in-settings) are.

Verified domains differ from the allowed email domains: those only restrict who can be a member and need no proof; a verified domain grants trust to the workspace's identity providers.

## Daily checks

A verified domain is checked again every day (`CheckInterval`), by an hourly pass of the API server (`CheckOnce`, run at start too). Each server takes a batch of the domains due (`FOR UPDATE SKIP LOCKED`), so two servers never check the same one:

| Lookup                                     | Outcome                                                                               |
|--------------------------------------------|---------------------------------------------------------------------------------------|
| The record holds the value                 | Still verified; a suspended domain is resumed                                         |
| An answer without it (no such name too)    | Suspended (`suspended_at`): it no longer counts, until a check finds the record again |
| The DNS did not answer (timeout, SERVFAIL) | Nothing changes; it is checked again the next day                                     |

A domain suspended for a week (`SuspensionGrace`) goes back to pending, which frees it for another workspace. Each change is recorded in the admin log, without an admin: subject `workspace_domain`, metadata `workspace`, `domain` and `status` (`verified` when resumed, `suspended`, `pending` when released).

## Statuses

| Status      | Meaning                                                 |
|-------------|---------------------------------------------------------|
| `pending`   | The record was not found yet                            |
| `verified`  | The record was found, and the last check found it again |
| `suspended` | Verified, but the last check did not find the record    |

## Handler

| Method            | Description                                                                                                               |
|-------------------|---------------------------------------------------------------------------------------------------------------------------|
| `Instance.List`   | The domains of a workspace, by name, with their status and TXT record                                                     |
| `Instance.Add`    | Adds a pending domain (`ErrInvalidDomain`, `ErrDomainExists`, `ErrTooManyDomains` past 20)                                |
| `Instance.Verify` | Looks up the record and verifies the domain (`ErrRecordNotFound`, `ErrLookupFailed`, `ErrDomainTaken`, `ErrNoSuchDomain`) |
| `Instance.Remove` | Removes a domain (`ErrNoSuchDomain`)                                                                                      |
| `Instance.Covers` | Whether an email address is on a domain the workspace verified and that is not suspended                                  |
| `CheckOnce`       | One pass of the daily checks                                                                                              |

`Add`, `Verify` and `Remove` record the admin's change in the admin log (`create`, `update` with `status: verified`, `delete`). The lookups use the system's resolver (`net.DefaultResolver`), ten seconds at most.

## Errors

| Error               | Description                                 |
|---------------------|---------------------------------------------|
| `ErrInvalidDomain`  | Not a domain name of at least two labels    |
| `ErrDomainExists`   | The workspace added this domain already     |
| `ErrTooManyDomains` | The workspace has `MaxDomains` (20) domains |
| `ErrNoSuchDomain`   | Not a domain of the workspace               |
| `ErrRecordNotFound` | The DNS answered without the record         |
| `ErrLookupFailed`   | The DNS did not answer: try again later     |
| `ErrDomainTaken`    | Another workspace verified this domain      |

## Metrics

Declared in [metrics.go](metrics.go) (`bp_domains_checks_...`).

| Metric  | Type    | Labels   | Description                                                                   |
|---------|---------|----------|-------------------------------------------------------------------------------|
| `total` | counter | `result` | Daily checks of the verified domains, by result (`found`, `missing`, `error`) |

## Dependencies

| Dependency                            | Description                               |
|---------------------------------------|-------------------------------------------|
| [`AdminLogs`](../adminlogs/README.md) | Records the changes of the domains        |
| `Resolver`                            | Looks up the TXT records (`net.Resolver`) |
| [`db.Handler`](../db/README.md)       | The domains (`workspace_domains`)         |
| `*zap.Logger`                         | Structured logging                        |

## fx integration

The module runs the daily checks, so it belongs to the API server's modules:

```go
fx.New(
    domains.Module,
    // ...
)
```
