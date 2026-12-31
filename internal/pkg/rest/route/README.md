# route

Route configuration types and helpers for the REST server.

## Overview

The `route` package provides the building blocks for registering typed REST routes: handler signatures, route options, response types, and pagination support.

## Handler types

Two generic handler signatures are available:

- `Handler[InputType]` — returns `(Response, error)` for routes with a JSON response body.
- `NoOutputHandler[InputType]` — returns `(http.Header, error)` for routes that only return headers (e.g. HEAD).

## Response

`Response` carries the status code, optional headers, and response body for a handler result:

```go
type Response struct {
    StatusCode int
    Headers    http.Header
    Response   any
}
```

## Route options

Options configure a route when registering it via `rest.AddRoute`:

| Option                               | Description                                                                                                                                                                 |
|--------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `WithDecodeBody()`                   | Decode request body as JSON into the input struct                                                                                                                           |
| `WithDescription(string)`            | Set route description (OpenAPI)                                                                                                                                             |
| `WithCustomMetric(string)`           | Name the route in the request metrics (`custom` label): only for routes worth watching on their own, a bounded static name `[a-z][a-z0-9_]*`, 64 characters at most         |
| `WithSummary(string)`                | Set route summary (OpenAPI)                                                                                                                                                 |
| `WithDeprecated()`                   | Mark route as deprecated (OpenAPI)                                                                                                                                          |
| `WithoutIntegrationCount()`          | Leave the calls of the route out of the calls per minute of the integrations: for those that answer what people do                                                          |
| `WithPagination()`                   | Enable pagination input parsing (Range header)                                                                                                                              |
| `WithPaginatedResponse()`            | Add 200/206/416 responses for paginated endpoints                                                                                                                           |
| `WithResponse()`                     | Add a response descriptor for a given status code: its body a pointer to a struct (a list is a struct wrapping it), or `nil` for no content; anything else fails at startup |
| `WithReadTimeout(time.Duration)`     | Override the read timeout for this route (see [timeout](../middlewares/timeout/README.md))                                                                                  |
| `WithRouteTimeout(time.Duration)`    | Override the request timeout for this route (see [timeout](../middlewares/timeout/README.md))                                                                               |
| `WithRatelimitAnonymous(uint32)`     | Override the anonymous rate limit for this route (see [ratelimit](../middlewares/ratelimit/README.md))                                                                      |
| `WithoutRatelimitAnonymous()`        | Disable anonymous rate limit for this route (see [ratelimit](../middlewares/ratelimit/README.md))                                                                           |
| `WithoutSpecs()`                     | Keep the route out of the OpenAPI spec: an internal tool clients never call (the monitoring probes)                                                                         |
| `WithRatelimitAuthenticated(uint32)` | Override the authenticated rate limit for this route (see [ratelimit](../middlewares/ratelimit/README.md))                                                                  |
| `WithoutRatelimitAuthenticated()`    | Disable authenticated rate limit for this route (see [ratelimit](../middlewares/ratelimit/README.md))                                                                       |
| `WithAllowedInReadOnly()`            | Run this write in a `read_only` workspace too (see [Workspace states](#workspace-states))                                                                                   |
| `WithAllowedInLocked()`              | Run this route in a `locked` workspace too, and so in a `read_only` one (see [Workspace states](#workspace-states))                                                         |
| `WithScope(string)`                  | Open the route to the integration tokens holding this scope (see [Integration scopes](#integration-scopes))                                                                 |
| `WithAllowedInRestrictedSession()`   | Serve a session restricted to adding a second factor (see [middlewares/auth](../middlewares/auth/README.md#second-factors))                                                 |
| `WithAnyIntegration()`               | Open the route to every integration token, whatever its scopes (see [Integration scopes](#integration-scopes))                                                              |

## Workspace states

A workspace-scoped route (its input embeds [`workspace.ValidWorkspace`](../middlewares/workspace/README.md#workspace-states)) runs in an `active` workspace, and its reads (`GET`, `HEAD`, `OPTIONS`) in a `read_only` one too. `WithAllowedInReadOnly()` lets a write run in a `read_only` workspace: keep it to the caller's own reading state (`POST /notifications/read`, `POST /chats/{id}/read`, `POST /chats/{id}/threads/{message_id}/read`, `POST /documents/{document_id}/opened`, `DELETE /chats/mls/welcomes/{welcome_id}`), reads sent as `POST` (`POST /documents/resolve`) and the caller's apps (`POST /oauth/requests/{id}`, `DELETE /oauth/grants/{id}`). `WithAllowedInLocked()` lets a route run in a `locked` workspace: keep it to what members need to leave with their data, such as deleting it (`DELETE /workspaces/members/me/data`).

The router puts the route's `WorkspaceStates` in the request context (`WithWorkspaceStates`) before decoding its input; `GetWorkspaceStates(r)` reads them back, reads included. It does the same for `WithAllowedInRestrictedSession()` (`WithAllowRestrictedSession`, read by `AllowsRestrictedSession(r)`).

## Pagination

### Input

`PaginationInput` parses a `Range` header with the format `items=<start>-<end>`. It is embedded in route input structs for paginated endpoints.

- Defaults to offset `0`, limit `20` when no Range header is provided; `LimitOr(n)` gives a route's own default page size instead (`n`, at most 100).
- Supports partial ranges: `items=5-` (default page size), `items=-49` (from 0).
- Maximum page size is `100`.
- Returns `InvalidRequest` errors for malformed ranges.

### Response

`MakePaginatedResponse` builds the response for paginated lists:

- Returns `200` when all items fit on a single page.
- Returns `206 Partial Content` with `Content-Range` and `Link` headers (first, prev, next, last) when pagination is active.
- Returns `416 Range Not Satisfiable` when the offset is beyond the total item count.

## Integration scopes

A route refuses [integration tokens](../middlewares/auth/README.md#integration-tokens) unless it declares a scope: nothing opens to integrations by accident.

- `WithScope("<area>:read")` or `WithScope("<area>:write")` opens it to the tokens holding that scope (a write scope includes its read scope). The rest server panics at registration on a scope the [integrations](../../integrations/README.md#scopes) do not know; a malformed scope, or a second scope, is an option error.
- `WithAnyIntegration()` (`ScopeAnyIntegration`, `*`) opens it to every integration token: the workspace's members, or a route whose handler checks the scope by what it reads (`auth.RequireScope`, as the files routes do).

Admin inputs refuse integration tokens whatever the scope. The router puts the route's scope in the request context (`WithScopeContext`, read with `GetScope`) before decoding its input, for the input checks. The spec shows it (see [OpenAPI and Swagger](#what-feeds-the-spec)).

## Request context

`WithRequest` / `GetRequest` store and retrieve the original `*http.Request` from the context. This is used by `MakePaginatedResponse` to generate `Link` headers with the correct path.

## Adding a route

Routes live in resource packages under `internal/pkg/rest/resources/<name>/`. Each route has its own file and follows strict naming conventions.

### 1. Create the route file

File name: `route_<method>[_<path>].go` (e.g. `route_get.go`, `route_patch_key.go`, `route_post.go`).

The file contains two functions:

- `Handle<Method>[<Path>]` — the handler logic
- `Register<Method>[<Path>]Route` — registers the route on the server

Examples: `HandleGetKey` / `RegisterGetKeyRoute`, `HandlePost` / `RegisterPostRoute`, `HandlePatchID` / `RegisterPatchIDRoute`.

Add the `//go:generate bptool inputs -in $GOFILE` directive for automatic input decoder generation.

```go
//go:generate bptool inputs -in $GOFILE

func (r *Resources) HandlePatchKey(ctx context.Context, in InputPatchKey) (route.Response, error) {
    // handler logic
}

func (r *Resources) RegisterPatchKeyRoute(s *rest.Server) {
    loc := i18n.DefaultLocale
    rest.AddRoute(
        s,
        ResourceID,
        http.MethodPatch,
        "/{key}",
        r.HandlePatchKey,
        route.WithDecodeBody(),
        route.WithResponse(http.StatusOK, &SettingOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Updated setting")),
        route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a setting")),
        route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a setting value by key")),
    )
}
```

For routes without a response body (e.g. HEAD), use `rest.AddNoOutputRoute` with a `NoOutputHandler` signature.

For routes that need custom timeouts (large uploads, long processing), use `WithReadTimeout` and/or `WithRouteTimeout`:

```go
rest.AddRoute(
    s, ResourceID, http.MethodPost, "/import",
    r.HandleImport,
    route.WithDecodeBody(),
    route.WithReadTimeout(30*time.Second),  // large request body
    route.WithRouteTimeout(60*time.Second), // long processing
)
```

Validation ensures `ReadTimeout <= RouteTimeout` at registration time. See the [`timeout` middleware](../middlewares/timeout/README.md) for details on how timeouts are enforced.

### 2. Define the input struct

In `inputs.go`, add an input struct embedding the appropriate auth struct and declaring fields with `json`, `path`, `query`, `header`, `validate`, and `description` tags:

```go
type InputPatchKey struct {
    auth.AuthenticatedInstanceAdmin

    Name  string `path:"key"   description:"Setting key"`
    Value string `json:"value" description:"New value"   validate:"required"`
}
```

#### Slice query parameters

Slice types are supported for `query` parameters. Values use **repeated query parameters** (`style: form`, `explode: true` in OpenAPI terms):

```
GET /resources?tags=foo&tags=bar&tags=baz
```

- `[]string` — assigned directly, no parsing needed.
- `[]T` for any other supported scalar (`types.IDV7`, `int32`, etc.) — each element is parsed individually. Errors include the index (e.g. `field IDs[2]: ...`).

```go
type InputGet struct {
    auth.AuthenticatedUser

    Tags   []string     `query:"tags"   description:"Filter by tags"`
    IDs    []types.IDV7 `query:"ids"    description:"Filter by IDs"`
}
```

### 3. Register in module.go

Call the `Register*Route` method from the module's `registerRoutes` function, which
is wired with `fx.Invoke` (the `New` constructor stays pure and registers nothing):

```go
var Module = fx.Module("rest/routes/settings",
    fx.Provide(fx.Annotate(New, fx.From(new(*settings.Instance)))),
    fx.Invoke(registerRoutes),
)

func registerRoutes(r *Resources, server *rest.Server) {
    r.RegisterGetRoute(server)
    r.RegisterGetKeyRoute(server)
    r.RegisterPatchKeyRoute(server) // <-- add here
}
```

> **Route ordering with gorilla/mux:** Literal paths must be registered **before** parameterized paths that could match the same segment. For example, `GET /settings/public` must be registered before `GET /settings/{key}`, otherwise the router matches `/settings/public` as `/{key}` with `key=public` and applies the wrong input parser and auth middleware.

### 4. Generate and build

Run `make generate` to produce the `.gen.go` input decoder file, then `make i18n-update` to extract new translatable strings.

## OpenAPI and Swagger

Route options feed directly into OpenAPI 3.0.3 spec generation. No separate spec file is maintained — the spec is built at runtime from registered routes.

### How it works

1. Each call to `rest.AddRoute` / `rest.AddNoOutputRoute` collects the `route.Options` (summary, description, responses, pagination, etc.) into an internal `s.routes` slice.
2. Standard error responses (`400`, `422`, `500`) are automatically added to every route.
3. On first request to the specs endpoint, `openapi3GenerateSpecs` iterates `s.routes` and builds the full OpenAPI 3.0.3 document:
   - **Paths and operations** are derived from the HTTP method and path pattern.
   - **Parameters** (`path`, `query`, `header`) are generated from input struct field tags (`path`, `query`, `header`, `description`, `validate`).
   - **Request body** schemas are generated from fields tagged with `json` when `WithDecodeBody()` is set.
   - **Responses** come from `WithResponse()` and `WithPaginatedResponse()` options.
   - **Summary / description / deprecated** come from their respective `With*` options.
4. The generated spec is cached per locale (translated strings change with locale).

### Serving

| Endpoint           | Instance setting         | Description                                      |
|--------------------|--------------------------|--------------------------------------------------|
| `OpenAPISpecsPath` | `common.specs_enabled`   | Serves the YAML spec                             |
| `SwaggerPath`      | `common.swagger_enabled` | Serves Swagger UI pointing at the specs endpoint |

### What feeds the spec

| Source                                 | Spec field                                                            |
|----------------------------------------|-----------------------------------------------------------------------|
| `WithSummary(s)`                       | `operation.summary`                                                   |
| `WithDescription(s)`                   | `operation.description`                                               |
| `WithDeprecated()`                     | `operation.deprecated`                                                |
| `WithoutSpecs()`                       | nothing: the route has no path or tag in the spec                     |
| `WithResponse(code, body, desc)`       | `operation.responses[code]`                                           |
| `WithPaginatedResponse(body, desc)`    | `operation.responses[200/206/416]`                                    |
| `WithDecodeBody()`                     | `operation.requestBody`                                               |
| `WithScope(s)`, `WithAnyIntegration()` | `operation.x-integration-scope` and a line of `operation.description` |
| Input struct `path` tags               | `operation.parameters` (in: path)                                     |
| Input struct `query` tags              | `operation.parameters` (in: query)                                    |
| Input struct `header` tags             | `operation.parameters` (in: header)                                   |
| Input struct `description` tags        | `parameter.description` / `schema.description`                        |
| Input struct `validate:"required"`     | `parameter.required` / `schema.required`                              |

Translatable strings passed to `WithSummary`, `WithDescription`, and `WithResponse` use the `documentation` i18n domain (`SPECS_DOC_DOMAIN`) so the spec is localized per request.

## Constants

| Constant           | Value             | Description                          |
|--------------------|-------------------|--------------------------------------|
| `DefaultPageSize`  | `20`              | Default number of items per page     |
| `MaxPageSize`      | `100`             | Maximum allowed page size            |
| `SPECS_DOC_DOMAIN` | `"documentation"` | i18n domain for OpenAPI spec strings |
