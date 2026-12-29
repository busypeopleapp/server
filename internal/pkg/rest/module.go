package rest

import (
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/gorilla/mux"
	"go.uber.org/fx"
	"go.uber.org/zap"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest/middlewares/appversion"
	authMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/cors"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	saasMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/saas"
	wsMiddleware "busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/config"
)

var initCallbacks []func(*Server) //nolint:gochecknoglobals // It's an exception.
var initCallbacksMtx sync.RWMutex

// OnInit registers a callback to be called when the server is created.
func OnInit(fn func(*Server)) {
	initCallbacksMtx.Lock()
	defer initCallbacksMtx.Unlock()
	initCallbacks = append(initCallbacks, fn)
}

// ResetCallbacks resets all callback to be called when the server is created.
// Mostly for tests.
func ResetCallbacks() {
	initCallbacksMtx.Lock()
	defer initCallbacksMtx.Unlock()
	initCallbacks = make([]func(*Server), 0)
}

// Module is the fx module for the rest.
var Module = fx.Module("rest",
	fx.Provide(newConfig),
	fx.Provide(New),
	fx.Invoke(registerHooks),
	fx.Invoke(func(lc fx.Lifecycle, s *Server, st *settings.Instance, b *broker.Instance) {
		registerDocsHooks(lc, s, st, b)
	}),
)

// Server is the REST HTTP server that manages routing, middleware, and OpenAPI specs.
type Server struct {
	appVersion          *appversion.Middleware
	auth                *authPkg.I
	authMiddleware      *authMiddleware.Middleware
	config              Config
	cors                *cors.Middleware
	inputParsersMu      sync.RWMutex
	inputParsers        map[string]map[string]route.InputDecoder
	localeMiddleware    *locale.Middleware
	logger              *zap.Logger
	noStore             map[string]struct{}
	rateLimitMiddleware *ratelimit.Middleware
	rawPrefixes         []rawPrefix
	remoteAddr          *remoteaddr.Resolver
	router              *mux.Router
	routeLabels         map[string]RouteLabels
	routes              []route.Options
	saasMiddleware      *saasMiddleware.Middleware
	specsMu             sync.RWMutex
	specsCache          map[string][]byte
	srv                 *http.Server
	// specsEnabled and swaggerEnabled follow the common.specs_enabled and
	// common.swagger_enabled instance settings.
	specsEnabled        atomic.Bool
	swaggerEnabled      atomic.Bool
	workspaceMiddleware *wsMiddleware.Middleware
}

// New creates a new Server from the provided dependencies, initializes the
// router and runs registered init callbacks.
func New(
	appVersion *appversion.Middleware,
	auth *authPkg.I,
	authMiddleware *authMiddleware.Middleware,
	corsMiddleware *cors.Middleware,
	localeMiddleware *locale.Middleware,
	rateLimitMiddleware *ratelimit.Middleware,
	saasMiddleware *saasMiddleware.Middleware,
	workspaceMiddleware *wsMiddleware.Middleware,
	cfg Config,
	logger *zap.Logger,
) *Server {
	s := &Server{
		appVersion:          appVersion,
		auth:                auth,
		authMiddleware:      authMiddleware,
		config:              cfg,
		cors:                corsMiddleware,
		inputParsers:        make(map[string]map[string]route.InputDecoder),
		localeMiddleware:    localeMiddleware,
		logger:              log.ComponentLogger(logger, "rest"),
		noStore:             make(map[string]struct{}),
		rateLimitMiddleware: rateLimitMiddleware,
		remoteAddr:          remoteaddr.New(cfg.TrustedProxies, "REST_TRUSTED_PROXIES", logger),
		routeLabels:         make(map[string]RouteLabels),
		saasMiddleware:      saasMiddleware,
		specsCache:          make(map[string][]byte),
		workspaceMiddleware: workspaceMiddleware,
	}
	s.initRouter()

	initCallbacksMtx.RLock()
	for _, fn := range initCallbacks {
		fn(s)
	}
	initCallbacksMtx.RUnlock()

	return s
}

// newConfig parses the REST configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("REST")
}

// registerHooks wires the HTTP server start/shutdown into the application
// lifecycle.
func registerHooks(lc fx.Lifecycle, s *Server) {
	lc.Append(fx.Hook{
		OnStart: s.Start,
		OnStop:  s.Shutdown,
	})
}
