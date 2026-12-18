---
name: rest-resource
description: How REST resources and routes are built in this Go server. Covers the internal/pkg/rest/resources/<name>/ layout, rest.AddRoute and its options, input structs with auth embeds and the generated input parser, output structs, and resterrors. Use when adding or changing an endpoint, a route handler, inputs.go or outputs.go, or REST error handling.
---

# REST resources

## Layout

Each resource in `internal/pkg/rest/resources/<name>/` has:

| File                             | Contents                                                                                                                                                                                              |
|----------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `module.go`                      | fx module, pure `New()` constructor, and `registerRoutes(r *Resources, server *rest.Server)` wired with `fx.Invoke` (see the `fx-modules` skill).                                                     |
| `dependencies.go`                | The minimal, exported local interfaces the resource needs from its service dependencies.                                                                                                              |
| `route_<method>[_<path>].go`     | One route each (`route_get.go`, `route_get_by_id.go`, `route_patch_me_password.go`), registered with `rest.AddRoute` (or variants). Contains the `//go:generate bptool inputs -in $GOFILE` directive. |
| `route_<method>[_<path>].gen.go` | Generated input parser: auth checks, JSON decoding, validation and field transforms. Registers via `init()` + `rest.OnInit`. Gitignored; never edit; run `make generate`.                             |
| `inputs.go`                      | Input structs with `json`, `validate` and `transform` tags. Auth requirements are embedded structs (e.g. `auth.AuthenticatedWorkspaceAdmin`).                                                         |
| `outputs.go`                     | Output structs with `json`, `validate` and `description` tags.                                                                                                                                        |

## Routes

`rest.AddRoute[InputType](server, domainID, method, path, handler, ...options)` creates a route at `/<domain-slug>/<path>`. `rest.AddNoOutputRoute` is the variant for handlers with no output.

Options (package `route`):

| Purpose            | Options                                                                                                                                                                                                                                            |
|--------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Input              | `WithDecodeBody()` (JSON body), `WithReadTimeout(d)` (big bodies)                                                                                                                                                                                  |
| Specification      | `WithSummary(s)`, `WithDescription(s)`, `WithResponse(status, schema, description)`, `WithPagination()` with `WithPaginatedResponse(schema, description)` (200 and 206), `WithDeprecated()`, `WithoutSpecs()` (internal routes such as the probes) |
| Access             | `WithAllowedInRestrictedSession()` (session and second-factor enrollment routes only), `WithScope("<area>:read\|write")` or `WithAnyIntegration()` (integration tokens), `WithAllowedInReadOnly()` and `WithAllowedInLocked()` (workspace states)  |
| Limits and metrics | `WithRouteTimeout(d)`, `WithRatelimitAnonymous(n)`, `WithRatelimitAuthenticated(n)`, `WithoutRatelimitAnonymous()`, `WithoutRatelimitAuthenticated()`, `WithCustomMetric(name)`                                                                    |

- Without an access option, a route refuses restricted sessions and integration tokens, refuses writes (anything but GET, HEAD, OPTIONS) in a read_only workspace, and refuses everything in a locked one. Add an option only when the route must serve them.
- Every response schema is a pointer to a struct (`&SessionOutput{}`), or `nil` without content: the server checks it at startup.
- `WithCustomMetric` gives the route its own `custom` label in the request metrics: use it only to tell apart routes worth watching on their own, with a bounded static name (`[a-z][a-z0-9_]*`, 64 characters at most).

The OpenAPI spec is generated from route definitions. Summaries, descriptions and `description:` tags are translatable: run `make i18n-update` after changing them (see the `i18n` skill).

## Errors

Handlers return `(route.Response, error)`.
- Known errors: return `resterrors.NewErrorType(details...)`. The `ErrorType` enum maps each type to an HTTP status and a translated message.
- Unknown errors are logged and returned as 500.
- Error messages are translated in the `REST_ERRORS_CONTEXT` i18n context.

## After changing a resource

1. `make generate` (input parsers and mocks).
2. Test the handler directly (see the `go-testing` skill).
3. Update the resource README's Endpoints table (see the `package-readme` skill).
