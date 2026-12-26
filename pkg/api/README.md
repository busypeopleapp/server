# api

The Go client of the BusyPeople REST API, generated from its OpenAPI document: a typed method for every route, a type for every input and output. It is a Go module of its own, `busypeople.tech/server/pkg/api`, versioned with the server: each release `vX.Y.Z` of the server is also tagged `pkg/api/vX.Y.Z`. Importing it pulls none of the server's dependencies, only the standard library and `github.com/oapi-codegen/runtime`.

```sh
go get busypeople.tech/server/pkg/api@v1.2.3
```

| Part                                  | Does                                                                                       |
|---------------------------------------|--------------------------------------------------------------------------------------------|
| [Client](#client)                     | `api.New` and its options: the server's address, the `*http.Client`, the session's headers |
| [Version check](#version-check)       | `api.New` refuses a server that does not speak the client's API                            |
| [Errors](#errors)                     | Every answer outside 2xx is an `*api.APIError`, matched with `errors.Is`                   |
| [Logs](#logs)                         | `WithLogger` logs every request at debug level                                             |
| [OpenAPI document](#openapi-document) | `api.OpenAPI()` and `api.OpenAPIJSON()`: the API's description, of the client's version    |
| [Regeneration](#regeneration)         | `make api-client` writes the document and the client, both committed                       |
| [Releases](#releases)                 | Tagged `pkg/api/vX.Y.Z` with the server                                                    |

## Client

`api.New` takes functional options and returns the generated `*api.ClientWithResponses`. Every call takes a context; its method is named after the route's operation (`WorkspacesBySlugSlugGetWithResponse` for `GET /workspaces/by_slug/{slug}`), and its answer has the decoded output by status (`JSON200`, `JSON201`...).

```go
c, err := api.New(ctx,
	api.WithURL("https://api.example.com"),
	api.WithHTTPClient(&http.Client{Timeout: 30 * time.Second}),
	api.WithTokenFunc(func(ctx context.Context) (string, error) { return store.Token(ctx) }),
	api.WithClientName("desktop/1.2.3"),
	api.WithDeviceName(deviceName),
	api.WithWorkspace(workspaceID.String()),
)
if err != nil {
	return err
}

res, err := c.WorkspacesBySlugSlugGetWithResponse(ctx, "acme")
if err != nil {
	return err
}
fmt.Println(res.JSON200.Name)
```

| Option                            | Does                                                                                                                                                                               |
|-----------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `WithURL(u)`                      | The address of the API, such as `https://api.example.com`. Required                                                                                                                |
| `WithHTTPClient(c)`               | The client requests go through, `http.DefaultClient` by default: give one with a timeout                                                                                           |
| `WithToken(token)`                | The session's token, sent as `Authorization: Bearer` on every request                                                                                                              |
| `WithTokenFunc(f)`                | The token of each request, such as the latest one a refresh returned; none sent when empty                                                                                         |
| `WithClientName("desktop/1.2.3")` | `X-BusyPeople-Client`: what the client is, which names the session at sign-in, and which the instance refuses when older than its minimum ([Errors](#errors))                      |
| `WithDeviceName(name)`            | `X-BusyPeople-Device`, percent-encoded: the name of the device the app runs on, as its user set it ("Julien's MacBook Pro"), shown as the session's `device_name`; none when empty |
| `WithWorkspace(id)`               | `X-BusyPeople-Workspace` on every request, unless a call's params give another                                                                                                     |
| `WithHeader(key, value)`          | Any other header on every request, unless the call sets it                                                                                                                         |
| `WithLogger(l)`                   | Logs every request at debug level (see [Logs](#logs))                                                                                                                              |
| `WithoutVersionCheck()`           | Skips the [version check](#version-check)                                                                                                                                          |

A call can still set its own headers, with its params or a `RequestEditorFn`: they win over the client's.

The `Transport` of the client given to `WithHTTPClient` is a hook on every call, to add a header, measure, trace or retry:

```go
type timing struct{ next http.RoundTripper }

func (t timing) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	res, err := t.next.RoundTrip(req)
	metrics.Observe(req.Method, req.URL.Path, time.Since(start))
	return res, err
}

c, err := api.New(ctx,
	api.WithURL("https://api.example.com"),
	api.WithHTTPClient(&http.Client{Timeout: 30 * time.Second, Transport: timing{next: http.DefaultTransport}}),
)
```

The [package's documentation](doc.go) has an example of each option.

### Signing in from an app

A desktop or mobile app signs in through the browser with PKCE, then exchanges the code the browser hands it, with its verifier:

```go
res, err := c.SessionsPostWithResponse(ctx, nil, api.SessionsPostJSONRequestBody{
	Code:         &code,
	CodeVerifier: &verifier,
})
if err != nil {
	return err
}
token := res.JSON201.Session.Token
```

The answer's `session.authenticated_at` is the browser's: the app's session counts as a recent sign-in no longer than the browser's did.

A change that needs a recent confirmation (a second factor, a linked provider, a first password, ending the other sessions) answers `403 RecentAuthRequired` when it is older than five minutes. The app can confirm at `POST /sessions/reauth` with a password or an authenticator code; for a user who confirms with a security key, a passkey or a provider, it hands the confirmation over from the browser instead, the same way: the browser asks `POST /sessions/app` with `intent` `reauth` (confirming there first if needed), and the app trades the code it gets, with its own session:

```go
res, err := c.SessionsReauthPostWithResponse(ctx, api.SessionsReauthPostJSONRequestBody{
	Code:         &code,
	CodeVerifier: &verifier,
})
if errors.Is(err, api.ErrUnauthorized) {
	// Refused, and used up: start the hand-off again.
}
```

The two codes do not mix: a `reauth` code opens no session, and a sign-in code confirms nothing.

It keeps the session alive with `GET /sessions/refresh`, whose answer has the session's new token:

```go
res, err := c.SessionsRefreshGetWithResponse(ctx)
if errors.Is(err, api.ErrUnauthorized) {
	// The session ended: sign in again.
}
```

## Version check

`api.New` asks the server its version (`GET /monitoring/version`, without the token, so that an expired one does not stop the app from refreshing it), and compares it with `api.Version`, the server's version the client was released with. The server speaks the client's API when its version has:

- the same major version;
- the same minor version or a later one: an older one may lack routes the client knows.

A server that is not a release (`0.0.0`, a development build) always does. Otherwise `api.New` returns an `*api.VersionError`, with both versions, which `errors.Is` matches with `api.ErrIncompatibleVersion`.

| Client   | Server   | Compatible |
|----------|----------|------------|
| `v1.3.0` | `v1.3.2` | Yes        |
| `v1.3.0` | `v1.5.0` | Yes        |
| `v1.3.0` | `v1.2.9` | No         |
| `v1.3.0` | `v2.0.0` | No         |
| `v1.3.0` | `0.0.0`  | Yes        |

## Errors

Every answer outside 2xx is returned as the call's error, an `*api.APIError` with the HTTP status and the API error's `type`, `message`, `details`, `fields` and `data`. `errors.Is` matches it with:

| Sentinel                   | Status |
|----------------------------|--------|
| `api.ErrUnauthorized`      | `401`  |
| `api.ErrForbidden`         | `403`  |
| `api.ErrNotFound`          | `404`  |
| `api.ErrConflict`          | `409`  |
| `api.ErrInvalid`           | `422`  |
| `api.ErrAppUpdateRequired` | `426`  |

```go
_, err := c.WorkspacesBySlugSlugGetWithResponse(ctx, "acme")
var apiErr *api.APIError
switch {
case errors.Is(err, api.ErrNotFound):
	// No such workspace.
case errors.As(err, &apiErr):
	log.Printf("%d %s: %s", apiErr.Status, apiErr.Type, apiErr.Message)
case err != nil:
	// The network, the context...
}
```

The answers' `JSON4xx` and `JSON5xx` fields are therefore always empty.

An instance can refuse the apps older than a minimum version of each kind (`desktop`, `android`, `iphone`, `ipad`, `cli`), as `WithClientName` names them: every route then answers `426 AppUpdateRequired`, matched by `api.ErrAppUpdateRequired`, except `GET /licences`, `GET /monitoring/version`, `GET /settings/public` (whose `app_min_versions` gives the minimums in force) and `DELETE /sessions`, so that the app can tell its user and sign out. `APIError.AppUpdate()` gives the kind and the minimum:

```go
var apiErr *api.APIError
if errors.As(err, &apiErr) {
	if update, ok := apiErr.AppUpdate(); ok {
		fmt.Printf("Update BusyPeople to version %s or later to use this workspace\n", update.MinVersion)
	}
}
```

## Logs

`WithLogger` takes any `Logger`, the `DebugContext` method of an `*slog.Logger`. Every request is logged at debug level with its method, path, status, duration and error: never its query, headers or bodies, which may hold tokens.

```go
c, err := api.New(ctx, api.WithURL(u), api.WithLogger(slog.Default()))
```

## OpenAPI document

The module embeds the OpenAPI 3 document it was generated from, for clients that read the API's description: request templates, schema checks, lists of routes, completion.

```go
spec := api.OpenAPIJSON() // compact JSON, faster to decode
yaml := api.OpenAPI()     // the same document in YAML
```

| Function            | Returns                                                                                 |
|---------------------|-----------------------------------------------------------------------------------------|
| `api.OpenAPI()`     | The document in YAML, as `openapi.yaml`                                                 |
| `api.OpenAPIJSON()` | The same document as compact JSON (`openapi.json`), routes and fields in the same order |

Both describe the API of the module's version: their `info.version` is `api.Version`, and they are the routes the client was generated from. Each call returns a copy. Clients in other languages can read the same files from the repository at the `pkg/api/vX.Y.Z` tag, or from the server's GitHub release, which attaches both.

## Regeneration

`openapi.yaml`, `openapi.json` and `client.gen.go` are generated, and committed: the module is consumed with `go get`, which runs no generator. `make api-client`, at the repository's root, rewrites them:

1. [`cmd/specs`](../../cmd/specs/README.md) writes the API's OpenAPI document in `openapi.yaml`, from the routes, without running the server, and the same document as compact JSON in `openapi.json`, keeping the order of every mapping ([`yamljson`](../../internal/pkg/yamljson/README.md)); its `info.version` is `version.go`'s `Version`;
2. [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen), configured by [`configs/oapi-codegen.yaml`](../../configs/oapi-codegen.yaml), generates `client.gen.go` from it;
3. its own constructor and options (`NewClient`, `WithHTTPClient`, `ClientOption`...) are made unexported, replaced by `api.New` and its options.

`make generate` runs it last. `make api-client-check`, run by `make lint` (and so CI) and by the `Release` workflow, runs it again and fails when a committed file differs, or `openapi.json` is missing: a change to a route, an input or an output is committed with its client and its document, and no release ships a stale one.

Never edit `openapi.yaml`, `openapi.json` or `client.gen.go`: the hand-written code is in `client.go`, `options.go`, `errors.go`, `openapi.go` and `version.go`.

## Releases

The module is versioned with the server: the `Release` workflow (see [CONTRIBUTING.md](../../CONTRIBUTING.md#releases)) first checks that the committed client and document match the routes (`make api-client-check`), then writes `vX.Y.Z` in `version.go` and as the document's `info.version` (`make api-client` again) in the commit of the changelog, and tags that commit both `vX.Y.Z` and `pkg/api/vX.Y.Z`, even when no route changed. The `pkg/api/vX.Y.Z` tags only publish the Go module, and run nothing.

## Dependencies

| Dependency                                                                   | Description                                   |
|------------------------------------------------------------------------------|-----------------------------------------------|
| [`github.com/oapi-codegen/runtime`](https://github.com/oapi-codegen/runtime) | Encodes the parameters of the generated calls |
| Standard library                                                             | HTTP, JSON, `log/slog`'s interface            |
