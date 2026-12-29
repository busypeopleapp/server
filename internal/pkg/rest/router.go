package rest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/go-http-utils/headers"
	"github.com/go-playground/validator/v10"
	"github.com/gorilla/mux"
	"github.com/gosimple/slug"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	authMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/logger"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/internal/pkg/rest/middlewares/timeout"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

// AddRoute registers a route expecting an input and returning an output.
// As route definitions are run on startup, it panics if an error occurs.
func AddRoute[InputType any](
	s *Server,
	resource, method, path string,
	handler route.Handler[InputType],
	options ...route.Option,
) {
	options = append(options, withInput(new(InputType)))
	s.addRoute(resource, method, path, func(opts route.Options) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx := route.WithRequest(r.Context(), r)
			input, err := s.decodeInput(r, opts)
			if s.handleError(ctx, w, err) {
				return
			}
			typedInput, hasInput := input.(InputType)
			if hasInput {
				resp, handlerErr := timeoutHandler(ctx, handler, typedInput, s.logger)
				if s.handleError(ctx, w, handlerErr) {
					return
				}
				s.writeResponse(w, r, resp)
			}
		}
	}, options)
}

// AddNoOutputRoute registers a route expecting an input and has no output.
// As route definitions are run on startup, it panics if an error occurs.
func AddNoOutputRoute[InputType any](
	s *Server,
	resource, method, path string,
	handler route.NoOutputHandler[InputType],
	options ...route.Option,
) {
	options = append(options, withInput(new(InputType)))
	s.addRoute(resource, method, path, func(opts route.Options) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx := route.WithRequest(r.Context(), r)
			input, err := s.decodeInput(r, opts)
			if s.handleError(ctx, w, err) {
				return
			}
			typedInput, hasInput := input.(InputType)
			if hasInput {
				headers, handlerErr := timeoutHandler(ctx, handler, typedInput, s.logger)
				if s.handleError(ctx, w, handlerErr) {
					return
				}
				s.writeNoContent(w, headers)
			}
		}
	}, options)
}

func timeoutHandler[In any, Out any](
	ctx context.Context,
	handler func(context.Context, In) (Out, error),
	in In,
	logger *zap.Logger,
) (Out, error) {
	type result struct {
		out Out
		err error
	}
	ch := make(chan result, 1)
	go func() {
		out, err := handler(ctx, in)
		ch <- result{out, err}
	}()

	select {
	case <-ctx.Done():
		var zero Out
		cause := context.Cause(ctx)
		if errors.Is(cause, timeout.ErrTimeout) {
			return zero, resterrors.NewServerTimeout()
		}
		if errors.Is(cause, context.Canceled) {
			// The client went away: nothing to log.
			return zero, resterrors.NewClientClosedRequest()
		}
		logger.Warn("request context is done but not from timeout", zap.Error(cause))
		return zero, resterrors.NewServer()
	case res := <-ch:
		return res.out, res.err
	}
}

func (s *Server) addRoute(
	resource, method, path string,
	makeHandler func(route.Options) http.HandlerFunc,
	options []route.Option,
) {
	loc := i18n.DefaultLocale
	method = strings.ToUpper(strings.TrimSpace(method))
	fullPath := getPathInResource(resource, path)
	name := getRouteName(resource, method, path)

	if err := s.checkRouteSpecs(name, method, fullPath); err != nil {
		panic(err)
	}

	optsToApply := []route.Option{
		route.WithResponse(
			http.StatusBadRequest,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Request is invalid"),
		),
		route.WithResponse(
			http.StatusUnprocessableEntity,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Request parameters are invalid"),
		),
		route.WithResponse(
			http.StatusInternalServerError,
			&resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A server error occurred"),
		),
	}
	optsToApply = append(optsToApply, options...)
	optsToApply = append(optsToApply,
		withPath(fullPath),
		withName(name),
		withMethod(method),
		withTag(resource),
		withResource(getResource(resource)),
	)

	routeOpts := route.Options{}

	for _, opt := range optsToApply {
		if err := opt(&routeOpts); err != nil {
			panic(fmt.Errorf("invalid option: %w", err))
		}
	}
	if !routeOpts.AnyAppVersion {
		if routeOpts.Responses == nil {
			routeOpts.Responses = make(map[int]route.ResponseDescriptor)
		}
		routeOpts.Responses[http.StatusUpgradeRequired] = route.ResponseDescriptor{
			Schema: &resterrors.Error{},
			Description: loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"AppUpdateRequired: the app is older than the instance's minimum version of it (see app_min_versions of GET /settings/public): update it",
			),
		}
	}
	if sc := routeOpts.Scope; sc != "" && sc != route.ScopeAnyIntegration && !integrations.Scope(sc).Known() {
		panic(fmt.Errorf("route [%s %s]: unknown integration scope %q", method, fullPath, sc))
	}

	s.router.HandleFunc(fullPath, s.withCachePolicy(resource, makeHandler(routeOpts))).
		Methods(method, http.MethodOptions).
		Name(name)
	s.routes = append(s.routes, routeOpts)
	s.routeLabels[name] = RouteLabels{Resource: routeOpts.Resource, Custom: customOrNone(routeOpts.CustomMetric)}
}

// AddRawRoute registers a plain HTTP handler, outside the typed
// input/output pipeline: no input parser, no JSON response, no OpenAPI
// entry. Use it only for what that pipeline cannot do, like a WebSocket
// upgrade. The server middlewares still run, and the handler must check
// authentication itself. Integration tokens are refused there: a raw
// route declares no integration scope.
func (s *Server) AddRawRoute(resource, method, path string, handler http.HandlerFunc) {
	method = strings.ToUpper(strings.TrimSpace(method))
	name := getRouteName(resource, method, path)
	guarded := func(w http.ResponseWriter, r *http.Request) {
		if err := authMiddleware.RefuseIntegration(r.Context()); err != nil {
			if restErr, ok := errors.AsType[*resterrors.Error](err); ok {
				s.SendError(r.Context(), w, restErr)
				return
			}
		}
		handler(w, r)
	}
	s.router.HandleFunc(getPathInResource(resource, path), s.withCachePolicy(resource, guarded)).
		Methods(method).
		Name(name)
	s.routeLabels[name] = RouteLabels{Resource: getResource(resource), Custom: noCustom}
}

// AddRawPrefix serves every request under a path prefix with a plain HTTP
// handler, before the router: for protocols the REST pipeline cannot
// carry, like CalDAV (its own OPTIONS, Basic credentials). Only the
// client address and request id middlewares run, with the default
// timeout: the handler checks authentication itself. Call it
// before the server starts.
func (s *Server) AddRawPrefix(prefix string, handler http.Handler) {
	prefix = strings.TrimSuffix(prefix, "/")
	s.AddRawMatch(func(path string) bool {
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	}, handler)
}

// AddRawMatch is [Server.AddRawPrefix] for the paths `match` accepts, when
// a prefix would take routes of the router too (the OAuth endpoints of a
// workspace, `/oauth/<slug>/token`, beside the `/oauth/grants` routes).
// Matches are tried in the order they were added.
func (s *Server) AddRawMatch(match func(path string) bool, handler http.Handler) {
	s.rawPrefixes = append(s.rawPrefixes, rawPrefix{match: match, handler: handler})
}

// rawPrefix is a set of paths served by a plain handler.
type rawPrefix struct {
	match   func(path string) bool
	handler http.Handler
}

// Handler is the HTTP handler of the server: its raw prefixes, then its
// router, measured. The server listens with it; tests can serve it.
func (s *Server) Handler() http.Handler {
	return s.rootHandler()
}

// Routes are the options of the routes added so far, in their order: what
// the middlewares read of them, such as the rate limits.
func (s *Server) Routes() []route.Options {
	return slices.Clone(s.routes)
}

// rootHandler serves the raw prefixes, then the router. Their errors are
// never cached.
func (s *Server) rootHandler() http.Handler {
	raw := make([]rawPrefix, 0, len(s.rawPrefixes))
	for _, p := range s.rawPrefixes {
		raw = append(raw, rawPrefix{match: p.match, handler: timeout.Middleware(nil, s.config.Timeout)(
			s.remoteAddr.Middleware(requestid.Middleware(p.handler)),
		)})
	}
	measured := Instrument(s.router)
	return noStoreErrorsHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, p := range raw {
			if p.match(r.URL.Path) {
				p.handler.ServeHTTP(w, r)
				return
			}
		}
		measured.ServeHTTP(w, r)
	}))
}

func (s *Server) initRouter() {
	s.router = mux.NewRouter()

	// Always routed: the handlers answer 404 while they are turned off (the
	// common.specs_enabled and common.swagger_enabled instance settings), so
	// the settings apply without a restart.
	s.router.HandleFunc(OpenAPISpecsPath, s.openapi3Handler)
	s.router.HandleFunc(SwaggerPath, s.swaggerHandler)
	s.router.HandleFunc(fmt.Sprintf("%s/", SwaggerPath), s.swaggerHandler)
	s.router.HandleFunc(fmt.Sprintf("%s/{file}", SwaggerPath), s.swaggerHandler)
}

func (s *Server) checkRouteSpecs(name, method, path string) error {
	if method == http.MethodOptions {
		return errors.New("cannot add route: OPTIONS is reserved for CORS")
	}
	if s.router.Get(name) != nil {
		return fmt.Errorf("cannot add route: name [%s] is already registered", name)
	}

	if path == OpenAPISpecsPath {
		return fmt.Errorf("%s path is reserved to OpenAPI specifications", OpenAPISpecsPath)
	}
	if path == SwaggerPath {
		return fmt.Errorf("%s path is reserved to Swagger UI", SwaggerPath)
	}

	if err := s.router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		methods, _ := route.GetMethods()
		pathTpl, _ := route.GetPathTemplate()
		for _, m := range methods {
			if m == method && pathTpl == path {
				return fmt.Errorf("cannot add route: [%s %s] is already registered", method, path)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return nil
}

func (s *Server) decodeInput(r *http.Request, opts route.Options) (any, error) {
	r = r.WithContext(route.WithScopeContext(
		route.WithAllowRestrictedSession(
			route.WithWorkspaceStates(r.Context(), opts.WorkspaceStates),
			opts.AllowRestrictedSession,
		),
		opts.Scope,
	))
	// A route opens to integration tokens only with a scope: refused
	// before anything is decoded, whatever its input checks.
	if err := authMiddleware.CheckIntegration(r); err != nil {
		return nil, err
	}
	readCtx := timeout.GetReadContext(r.Context())

	type decodeResult struct {
		input any
		err   error
	}
	ch := make(chan decodeResult, 1)
	go func() {
		s.inputParsersMu.RLock()
		methods, ok := s.inputParsers[opts.Path]
		if !ok {
			s.inputParsersMu.RUnlock()
			ch <- decodeResult{nil, fmt.Errorf("no input parser registered for route %s (missing go:generate?)", opts.Path)}
			return
		}
		decoder, ok := methods[opts.Method]
		s.inputParsersMu.RUnlock()
		if !ok {
			ch <- decodeResult{nil, fmt.Errorf("no input parser registered for route %s %s (missing go:generate?)", opts.Method, opts.Path)}
			return
		}

		input, err := decoder(r, opts.DecodeBody)
		ch <- decodeResult{input, err}
	}()

	select {
	case <-readCtx.Done():
		cause := context.Cause(readCtx)
		if errors.Is(cause, timeout.ErrReadTimeout) {
			return route.Response{}, resterrors.NewRequestTimeout()
		}
		if errors.Is(cause, context.Canceled) {
			return route.Response{}, resterrors.NewClientClosedRequest()
		}
		s.logger.Warn("read context is done but not from timeout", zap.Error(cause))
		return route.Response{}, resterrors.NewServer()
	case res := <-ch:
		return res.input, res.err
	}
}

func (s *Server) writeResponse(w http.ResponseWriter, r *http.Request, resp route.Response) {
	// A streamed body bypasses JSON marshalling and the output
	// validator: there is no struct to validate and the payload is
	// forwarded verbatim.
	if resp.Body != nil {
		s.streamResponse(w, resp)
		return
	}

	if resp.Response != nil {
		if err := Validator.Struct(resp.Response); err != nil {
			if _, ok := errors.AsType[*validator.InvalidValidationError](err); !ok {
				s.logger.Warn("invalid output", zap.Error(err))
				s.SendError(r.Context(), w, resterrors.NewServer())
				return
			}
		}
	}

	if resp.Headers != nil {
		s.writeHeaders(w, resp.Headers)
	}

	statusCode := resp.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}

	// Statuses 1xx, 204 and 304 forbid a response body (RFC 7230
	// §3.3.3). Calling JSON() with a non-nil payload triggers a
	// "request method or response status code does not allow body"
	// warning from net/http. A nil payload would also produce the
	// literal `null` JSON value, so this branch handles both.
	if statusForbidsBody(statusCode) {
		w.WriteHeader(statusCode)
		return
	}

	s.JSON(r.Context(), w, statusCode, resp.Response)
}

// streamResponse writes a raw body to the client.
//
// Content-Type and Content-Length are set from the response before the
// handler's own headers are merged, so a handler can override either (an
// attachment disposition, a cache policy, ...). `nosniff` is unconditional:
// these bytes are user-uploaded, and letting a browser second-guess the
// declared type is exactly how a benign-looking upload becomes stored XSS.
//
// A write failure part-way through cannot be reported to the client — the
// status line is long gone — so it is logged and the connection is left to
// close.
func (s *Server) streamResponse(w http.ResponseWriter, resp route.Response) {
	defer func() {
		if err := resp.Body.Close(); err != nil {
			s.logger.Warn("failed to close response body", zap.Error(err))
		}
	}()

	contentType := resp.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set(headers.ContentType, contentType)
	if resp.ContentLength > 0 {
		w.Header().Set(headers.ContentLength, strconv.FormatInt(resp.ContentLength, 10))
	}
	w.Header().Set(headers.XContentTypeOptions, "nosniff")

	if resp.Headers != nil {
		s.writeHeaders(w, resp.Headers)
	}

	statusCode := resp.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	w.WriteHeader(statusCode)

	if _, err := io.Copy(w, resp.Body); err != nil {
		s.logger.Warn("failed to stream response body", zap.Error(err))
	}
}

// statusForbidsBody reports whether the response status code carries
// no message body per RFC 7230 §3.3.3 — 1xx informational, 204 No
// Content, and 304 Not Modified.
func statusForbidsBody(code int) bool {
	return (code >= 100 && code < 200) || code == http.StatusNoContent || code == http.StatusNotModified
}

func (s *Server) writeNoContent(w http.ResponseWriter, headers http.Header) {
	if headers != nil {
		s.writeHeaders(w, headers)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeHeaders(w http.ResponseWriter, h http.Header) {
	for k, vals := range h {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
}

func (s *Server) handleError(ctx context.Context, w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}

	if restErr, ok := errors.AsType[*resterrors.Error](err); ok {
		s.SendError(ctx, w, restErr)
		return true
	}

	// A client that left cancels its request: the error it caused is
	// logged at debug level, even when a module wrapped it into another
	// (db.ErrDB) after logging the cause.
	level := zapcore.WarnLevel
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		level = zapcore.DebugLevel
	}
	logger.Get(ctx, s.logger).Log(level, "input parsing or handler returned an error", zap.Error(err))
	s.SendError(ctx, w, resterrors.NewServer())
	return true
}

func getResource(resource string) string {
	return slug.Make(resource)
}

func getPathInResource(resource, path string) string {
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "/" + getResource(resource) + path
}

func getRouteName(resource, method, path string) string {
	return strings.Join(
		[]string{
			getResource(resource),
			slug.Make(path),
			strings.ToLower(method),
		},
		"-",
	)
}

// RegisterInputParser registers a generated input decoder for a route path template and HTTP method.
func (s *Server) RegisterInputParser(pathTemplate, method string, decoder route.InputDecoder) {
	s.inputParsersMu.Lock()
	defer s.inputParsersMu.Unlock()
	if s.inputParsers[pathTemplate] == nil {
		s.inputParsers[pathTemplate] = make(map[string]route.InputDecoder)
	}
	s.inputParsers[pathTemplate][method] = decoder
}

func withMethod(method string) route.Option {
	return func(opts *route.Options) error {
		opts.Method = method
		return nil
	}
}

func withInput(input any) route.Option {
	return func(opts *route.Options) error {
		opts.Input = input
		return nil
	}
}

func withPath(path string) route.Option {
	return func(opts *route.Options) error {
		opts.Path = path
		return nil
	}
}

func withName(name string) route.Option {
	return func(opts *route.Options) error {
		opts.Name = name
		return nil
	}
}

func withResource(resource string) route.Option {
	return func(opts *route.Options) error {
		opts.Resource = resource
		return nil
	}
}

// customOrNone is the custom label of a route: its custom metric name, or N/A.
func customOrNone(custom string) string {
	if custom == "" {
		return noCustom
	}
	return custom
}

func withTag(tag string) route.Option {
	return func(opts *route.Options) error {
		opts.Tag = tag
		return nil
	}
}

// init registers a tag name function so that validation errors
// report JSON field names (e.g. "email") instead of Go struct names (e.g. "Email").
func init() {
	Validator.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name, _, _ := strings.Cut(fld.Tag.Get("json"), ",")
		if name == "-" {
			return ""
		}
		return name
	})
}
