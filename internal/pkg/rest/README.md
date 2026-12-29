# rest

HTTP REST server built on `gorilla/mux` with typed routing, OpenAPI spec generation, and Swagger UI.

## Overview

The `rest` package is the entry point for the HTTP server. It wires together routing, middleware, input decoding, output validation, error handling, and OpenAPI documentation. Resource packages under `resources/` register their routes on the server at startup.

## Server

`Server` is the central struct created via `fx` dependency injection. It holds the router, middleware references, registered routes, and OpenAPI spec cache.

```go
type Server struct { /* unexported fields */ }
```

`New(deps)` builds the server, initializes the router, runs `OnInit` callbacks, and registers `fx` lifecycle hooks for `Start` / `Shutdown`. The start fails, and the application with it, when the port cannot be opened (already taken, for example).

When the server stops, it takes no more requests, and those in progress have 4 s (`ShutdownTimeout`) to finish before they are cut. See [runner](../runner/README.md) for the whole stop.

## Configuration

Configuration is loaded from environment variables with the `REST_` prefix:

| Variable                       | Type             | Default                 | Description                                                                                                                                                                             | Validation                              |
|--------------------------------|------------------|-------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|-----------------------------------------|
| `REST_ADDR`                    | `string`         | `:8000`                 | Bind address                                                                                                                                                                            |                                         |
| `REST_PUBLIC_URL`              | `string`         | `http://localhost:8000` | Public URL used in OpenAPI specs, Swagger and as the base of the OAuth issuers and resources                                                                                            |                                         |
| `REST_PROFILING`               | `bool`           | `false`                 | Enable pprof profiling endpoints                                                                                                                                                        |                                         |
| `REST_TRUSTED_PROXIES`         | `[]netip.Prefix` |                         | Comma-separated IPs or CIDRs of the reverse proxies whose `X-Forwarded-For` gives the client address; empty, the header is ignored (see [remoteaddr](middlewares/remoteaddr/README.md)) | IPs or CIDRs, IPv4 or IPv6              |
| `REST_TIMEOUT_READ`            | `time.Duration`  | `10s`                   | Default read timeout for input decoding on all routes                                                                                                                                   | `min=1ms, max=1d`                       |
| `REST_TIMEOUT_DEFAULT`         | `time.Duration`  | `30s`                   | Default request timeout for handler execution on all routes                                                                                                                             | `min=1ms, max=1d, >= REST_TIMEOUT_READ` |
| `REST_TIMEOUT_HEADERS`         | `time.Duration`  | `5s`                    | Timeout for parsing HTTP headers                                                                                                                                                        | `min=1s, max=1h, <= REST_TIMEOUT_READ`  |
| `REST_TIMEOUT_KEEP_ALIVE`      | `time.Duration`  | `1m`                    | Keep-alive timeout for idle connections                                                                                                                                                 | `min=1s, max=1h`                        |
| `REST_RATELIMIT_ENABLED`       | `bool`           | `false`                 | Enable rate limiting                                                                                                                                                                    |                                         |
| `REST_RATELIMIT_ANONYMOUS`     | `uint32`         | `100`                   | Max requests per minute for anonymous clients                                                                                                                                           |                                         |
| `REST_RATELIMIT_AUTHENTICATED` | `uint32`         | `100`                   | Max requests per minute for authenticated clients                                                                                                                                       |                                         |

### API documentation

The OpenAPI specifications and the Swagger UI are turned on and off with instance settings of the `common` category, declared in [docs_settings.go](docs_settings.go). Both are off by default. They apply without a restart: `/specs` and `/swagger` are always routed and answer `404` while off, and the server reloads them when the settings-changed broker message names them.

| Setting                  | Type   | Default | Description                                                                                                                |
|--------------------------|--------|---------|----------------------------------------------------------------------------------------------------------------------------|
| `common.specs_enabled`   | `bool` | `false` | Serve the OpenAPI specifications at `/specs`; cannot be turned off while Swagger is on                                     |
| `common.swagger_enabled` | `bool` | `false` | Serve the Swagger UI at `/swagger`; cannot be turned on while the specifications are off, and is never served without them |

## Routing

### Registering routes

Routes are registered with `AddRoute` (JSON response) or `AddNoOutputRoute` (no body, 204):

```go
rest.AddRoute(s, resource, http.MethodGet, "/", handler, options...)
rest.AddNoOutputRoute(s, resource, http.MethodHead, "/", handler, options...)
```

`Server.AddRawRoute(resource, method, path, handler)` registers a plain `http.HandlerFunc` outside that pipeline: no input parser, no JSON response and no OpenAPI entry, while the server middlewares still run. It exists for what the pipeline cannot do, like the realtime WebSocket upgrade; the handler checks authentication itself. It refuses [integration tokens](middlewares/auth/README.md#integration-tokens) (`403 IntegrationScope`).

`Server.AddRawPrefix(prefix, handler)` serves every request under a path prefix with a plain `http.Handler`, before the router and its middlewares: for protocols the pipeline cannot carry, like [CalDAV](../caldav/README.md) (its own `OPTIONS`, Basic credentials that the auth middleware would refuse). Only the client address and request id middlewares run, with the default timeout. Call it before the server starts.

`Server.AddRawMatch(match, handler)` does the same for the paths a function matches, so a raw protocol can share a prefix with REST routes: the [OAuth endpoints](../oauthserver/README.md) take only `/oauth/<slug>/{authorize,token,register}`, leaving `/oauth/requests` and `/oauth/grants` to the [oauth resource](resources/oauth/README.md). `AddRawPrefix` is `AddRawMatch` with a prefix test.

`Server.Routes()` returns a copy of the options of the routes added so far, the ones the middlewares read (such as the [rate limits](middlewares/ratelimit/README.md)): tests check a route's options with it.

Every route documents a `426` answer (`AppUpdateRequired`, see the [appversion middleware](middlewares/appversion/README.md)), except those registered with `route.WithAnyAppVersion()`, which take any app version.

See the [route](route/) package for handler signatures, options, and naming conventions.

### Integration tokens

A route refuses [integration tokens](middlewares/auth/README.md#integration-tokens) unless it declares a scope ([`route.WithScope` or `route.WithAnyIntegration`](route/README.md#integration-scopes)). Before decoding an input, the server puts the route's scope in the request context and refuses an integration token the route does not open to (`403 IntegrationScope`, its details naming the scope missing); the input checks run the same check again, and the admin inputs refuse integrations whatever the scope. `AddRoute` panics on a scope the [integrations](../integrations/README.md#scopes) do not know.

In the OpenAPI document, the `integrationToken` bearer scheme describes these tokens, and each operation open to them carries `x-integration-scope` (its scope, or `*` for any integration token) and a line of its description saying so.

### OpenAPI schemas

Schemas are derived from the input and output structs. Beyond the plain Go kinds: `time.Time` is a `date-time` string, `types.IDV7` a `uuid` string (`NullIDV7` nullable), and neither of these two formats carries an example, `json.RawMessage` a free-form object (`additionalProperties: true`), and `[]byte` a base64 string (`format: byte`) whose `min`/`max`/`len` validations, counted in bytes, become base64 lengths.

`validate` tags become schema constraints: `required`, `min`, `max` and `len` (lengths, item or property counts, or bounds for numbers), `oneof` (an enum), `eq` (an enum of one value, or an exact length), `email`, `number` (a string of digits: a pattern) and `datetime` (a `date`, `date-time` or `time` format from its Go layout). The `required_*` and `excluded_*` validators, which depend on other fields, leave the field optional: its description tells when it is needed or refused. The validators after `dive` apply to the items of an array or the values of a map, and may dive again. String values that YAML 1.1 parsers would read as booleans or null (`off`, `yes`, `no`, `~`...) are double-quoted, so client generators keep them as strings.

### OpenAPI components

Parts that repeat across operations are defined once under `components` and referenced with `$ref`:

- every input and output struct is a schema under `components/schemas`, named after its package and type (`projectsTaskOutput`). A named struct used as an array item or map value is one too, referenced wherever it is used (`labelsrestLabelOutput` for the labels of tasks and pages); a nested struct field stays inline. A request body is named after its input, or after the one struct the input embeds for all its JSON fields, so inputs embedding the same body (`labelsrest.CategoryBody`) share its schema;

- the pagination headers (`Content-Range`, `Link`) live under `components/headers` when a route is paginated. The rate-limit headers (`X-Ratelimit-Limit`, `X-Ratelimit-Remaining`, `X-Ratelimit-Reset`) are not declared on the responses, as no response can declare every one: they are described once in `info.description` when rate limiting is enabled;
- an error response shared by several operations, with the same status code, description and headers, lives under `components/responses`. Its name is `error<code>` when the code has a single shared response, or when it is the most used response with the server's own text for that code and no pagination headers (`Request is invalid` for 400, `A server error occurred` for 500, and the texts of 403, 408, 416, 422, 429 and 503). Otherwise it is `error<code>`, followed by the CamelCase words of its description when the text differs from the server's text, such as `error404ProjectDoesNotExist`, and by `Paginated` for the pagination headers, such as `error400Paginated`. Responses that would still share a name get a short hash of their description and headers. Names come from the English text in every locale, and the description of the component is translated. A response used by a single operation stays inline;
- a parameter defined identically (name, location, description, required and schema) by at least two operations lives under `components/parameters`. It is named after its name and location: `WorkspaceHeader` for `x-busypeople-workspace`, `RangeHeader` for `range`. When several definitions share a name (the `id` path parameter), one described as `Identifier of the <words>` is named after those words and `Id`, such as `ChatIdPath` for "Identifier of the chat" (the words stop at the first character that is not a letter or a space). Identifiers that give the same words are named after their whole description: "Identifier of the event, series or changed occurrence" is `EventSeriesOrChangedOccurrenceIdPath` next to `EventIdPath`. Only definitions that still share a name get a hash. Otherwise the most used definition keeps the name, and the others are named after their description, such as `IdentifierOfTheDocumentPath`. A definition that is the same parameter, only optional, gets an `Optional` suffix (`WorkspaceHeaderOptional`).

Defaults are set once at the root of the document, and an operation only states what differs:

- `security`: the requirement most operations use is the root default. Operations using it inherit it, operations with another requirement keep their own, and operations without authentication carry `security: []`;
- `x-timeout` is the default timeout of the routes; `x-ratelimit-authenticated` is the authenticated limit, which applies to every operation; `x-ratelimit-anonymous` is the anonymous limit, which applies to the operations without authentication. An operation carries one of them only when its value differs from the default. The value `disabled` on an operation turns that limit off for it.

Components are built with the locale of the request, like the operations that reference them.

### Input decoding

Each route file includes a `//go:generate bptool inputs -in $GOFILE` directive. The generator produces a `.gen.go` file that registers an `InputDecoder` via `RegisterInputParser`. At request time, the decoder:

1. Reads path, query, and header parameters from struct tags.
2. Optionally decodes the JSON body (when `WithDecodeBody()` is set).
3. Runs struct validation via the shared `Validator`.

### Output handling

`writeResponse` validates the response struct, writes headers, and serializes JSON. `writeNoContent` writes 204 with optional headers.

### Error handling

`handleError` checks if the error is a `*resterrors.Error` and sends it directly. Any other error is logged and sent as a 500 server error.

### Caching

Every error (status 400 and above) is sent with `Cache-Control: no-store`, which replaces the policy a route set for its success answer: some errors are cacheable by default, and browsers keep a `410` without an expiry. One writer around the whole server does it, so it also covers the errors of the middlewares, of raw routes and prefixes, and the router's own `404` and `405`.

A successful answer has the `Cache-Control` its handler gives, none by default. `Server.NoStore(resource)` sends those of all the routes of a resource with `private, no-store`: use it when what is read depends on a secret sent in a header, so that one URL gives different answers (the [guest](resources/guest/README.md) and [sessions](resources/sessions/README.md) resources). Its handlers then set no `Cache-Control` of their own.

## Middleware stack

Middleware is applied in order during `start`:

- **[Timeout](middlewares/timeout/README.md)** — first so the deadline covers the entire request lifecycle, including all subsequent middlewares and the handler
- **[CORS](middlewares/cors/README.md)** — early to short-circuit preflight OPTIONS requests
- **[Remote Addr](middlewares/remoteaddr/README.md)** — extracts client IP from `X-Forwarded-For` or `RemoteAddr`; used by rate limit
- **[Request ID](middlewares/requestid/README.md)** — used by logger
- **[Logger](middlewares/logger/README.md)** — records the request log line; needs request ID
- **[Locale](middlewares/locale/README.md)** — detects the client locale for translated error messages
- **[App version](middlewares/appversion/README.md)** — answers `426 AppUpdateRequired` to an app older than the instance's minimum version of it (`X-BusyPeople-Client`), except on the routes registered with `route.WithAnyAppVersion()`; needs locale for error translation, before auth so that an old app is told to update whatever its session
- **[Auth](middlewares/auth/README.md)** — authenticates the caller (a session, or an integration's token, rate limited and recorded); needs locale for error translation
- **[Workspace](middlewares/workspace/README.md)** — resolves the workspace from the authenticated user; needs auth
- **[SaaS](middlewares/saas/README.md)** — gives the routes a SaaS calls the verifier of its tokens (`X-Saas-Token` header, the `saasToken` security scheme of the OpenAPI document)
- **[Rate Limit](middlewares/ratelimit/README.md)** — enforces per-client request rate limits; needs auth for user identification

## Metrics

The [metrics](../metrics/README.md) of the requests the router serves, declared in [metrics.go](metrics.go) (`bp_rest_requests_...`). Requests under a raw prefix (CalDAV) are measured by their own package.

| Metric             | Type      | Labels                                   | Description                                                                                                                                                                                                                                                                  |
|--------------------|-----------|------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `total`            | counter   | `method`, `resource`, `status`, `custom` | Requests answered; `resource` is the resource of the matched route (`calendars`), `unmatched` when none matched; `custom` is the name given with `route.WithCustomMetric`, `N/A` without; `method` is `other` when not a standard one; a handler that panics counts as `500` |
| `duration_seconds` | histogram | `method`, `resource`, `custom`           | Time to answer a request                                                                                                                                                                                                                                                     |
| `in_flight`        | gauge     |                                          | Requests being answered; an upgraded WebSocket is counted when it is upgraded, with status 101, and is no longer in flight                                                                                                                                                   |

A route is measured under its resource; give it a name with `route.WithCustomMetric` only to tell it apart from the others (a bounded, static name).

## Init callbacks

`OnInit(fn)` registers a callback invoked when the server is created. `ResetCallbacks()` clears all callbacks (used in tests).

## Sub-packages

| Package                      | Description                                          |
|------------------------------|------------------------------------------------------|
| [middlewares/](middlewares/) | HTTP middleware (auth, cors, locale, logger, etc.)   |
| [resources/](resources/)     | Resource route handlers (settings, users, etc.)      |
| [resterrors/](resterrors/)   | Typed REST error responses                           |
| [route/](route/)             | Route types, options, pagination, OpenAPI generation |
