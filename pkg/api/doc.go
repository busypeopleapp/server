// Package api is the Go client of the BusyPeople REST API, generated from
// its OpenAPI document: every route has a typed method, and every model a
// type.
//
// [New] checks that the server speaks the client's API (see [Version]),
// then returns the client. Its options set the server's address, the
// [*http.Client] calls go through, and the headers of every request: the
// session's token, what the client is, the workspace.
//
//	c, err := api.New(ctx,
//		api.WithURL("https://api.example.com"),
//		api.WithHTTPClient(&http.Client{Timeout: 30 * time.Second}),
//		api.WithToken(token),
//		api.WithClientName("desktop/1.2.3"),
//		api.WithWorkspace(workspaceID),
//	)
//	if err != nil {
//		return err
//	}
//	res, err := c.WorkspacesBySlugSlugGetWithResponse(ctx, "acme")
//	if errors.Is(err, api.ErrNotFound) {
//		// ...
//	}
//	workspace := res.JSON200
//
// # Options
//
// [WithURL] is the address of the API, the only option required:
//
//	c, err := api.New(ctx, api.WithURL("https://api.example.com"))
//
// [WithHTTPClient] is the [*http.Client] every call goes through,
// [http.DefaultClient] by default: give one with a timeout. Its Transport
// is a hook on every call, to add a header, measure, trace or retry:
//
//	type timing struct{ next http.RoundTripper }
//
//	func (t timing) RoundTrip(req *http.Request) (*http.Response, error) {
//		start := time.Now()
//		res, err := t.next.RoundTrip(req)
//		metrics.Observe(req.Method, req.URL.Path, time.Since(start))
//		return res, err
//	}
//
//	c, err := api.New(ctx,
//		api.WithURL("https://api.example.com"),
//		api.WithHTTPClient(&http.Client{
//			Timeout:   30 * time.Second,
//			Transport: timing{next: http.DefaultTransport},
//		}),
//	)
//
// [WithToken] is the session's token, sent as Authorization: Bearer on
// every request:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithToken(token))
//
// [WithTokenFunc] gives the token of each request instead, for a token
// that changes, such as the one each refresh of the session returns; an
// empty one sends none:
//
//	c, err := api.New(ctx, api.WithURL(u),
//		api.WithTokenFunc(func(ctx context.Context) (string, error) {
//			return keychain.Get(ctx, "busypeople-session")
//		}),
//	)
//
// [WithClientName] tells what the client is, as <kind>/<version> (web,
// desktop, android, iphone or ipad), sent as X-BusyPeople-Client: the
// server names the session with it at sign-in:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithClientName("desktop/1.2.3"))
//
// [WithDeviceName] is the name of the device the app runs on, as its user
// set it in their system, sent percent-encoded as X-BusyPeople-Device: the
// server names the session's device with it (device_name), beside the name
// the user gives the session:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithDeviceName(hostname))
//
// [WithWorkspace] is the workspace every request is about, sent as
// X-BusyPeople-Workspace, unless a call's params give another:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithWorkspace("0b5d6a3e-…"))
//
// [WithHeader] sets any other header on every request, unless the call
// sets it:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithHeader("Accept-Language", "fr"))
//
// [WithLogger] logs every request at debug level, with its method, path,
// status, duration and error, never its query, headers or bodies; any
// [Logger], such as an [*slog.Logger]:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithLogger(slog.Default()))
//
// [WithoutVersionCheck] makes [New] trust the server without asking its
// version, and so without a request:
//
//	c, err := api.New(ctx, api.WithURL(u), api.WithoutVersionCheck())
//
// A single call can still set its own headers with a [RequestEditorFn],
// which runs after the client's:
//
//	res, err := c.WorkspacesBySlugSlugGetWithResponse(ctx, "acme",
//		func(_ context.Context, req *http.Request) error {
//			req.Header.Set("Accept-Language", "de")
//			return nil
//		},
//	)
//
// # Errors
//
// Every answer outside 2xx is an [*APIError], returned as the call's error,
// which [errors.Is] matches with [ErrUnauthorized], [ErrForbidden],
// [ErrNotFound], [ErrConflict], [ErrInvalid] and [ErrAppUpdateRequired]
// (an app older than the instance's minimum version of it, see
// [APIError.AppUpdate]). A server that does not
// speak the client's API makes [New] return a [*VersionError], matched
// with [ErrIncompatibleVersion].
//
// # OpenAPI document
//
// [OpenAPI] returns the OpenAPI 3 document of the API in YAML, and
// [OpenAPIJSON] the same document as compact JSON, faster to decode, its
// routes and fields in the same order. It is the document the client was
// generated from: it describes the API of [Version], written as its
// info.version, for clients that read the API's description (request
// templates, schema checks, completion). Each call returns a copy.
//
// # Generated code
//
// The generated code is in client.gen.go, from openapi.yaml: make
// api-client writes it, openapi.yaml and openapi.json at the repository's
// root, and they are committed.
package api
