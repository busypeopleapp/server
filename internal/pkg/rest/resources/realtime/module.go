// Package realtime serves the realtime WebSocket, its tickets and presence
// over REST.
package realtime

import (
	"github.com/gorilla/websocket"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/cors"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// ResourceID is the REST resource identifier for realtime.
const ResourceID = "realtime"

// Module is the fx module for the realtime resource.
var Module = fx.Module("rest/routes/realtime",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance), new(*changes.Instance), new(*workspaces.Instance), new(*cors.Middleware)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the realtime handlers.
type Resources struct {
	changes    Changes
	logger     *zap.Logger
	origins    OriginChecker
	realtime   Realtime
	upgrader   websocket.Upgrader
	workspaces Workspaces
}

// New creates the realtime resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(rt Realtime, ch Changes, ws Workspaces, origins OriginChecker, logger *zap.Logger) *Resources {
	r := &Resources{
		changes:    ch,
		logger:     log.ComponentLogger(logger, "rest", "routes", "realtime"),
		origins:    origins,
		realtime:   rt,
		workspaces: ws,
	}
	r.upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin:     origins.AllowsOrigin,
	}
	return r
}

// registerRoutes registers the realtime routes. Literal paths first.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterPostTicketRoute(server)
	r.RegisterGetEventsRoute(server)
	r.RegisterPutPresenceRoute(server)
	r.RegisterGetPresenceRoute(server)
	r.RegisterSocketRoute(server)
}
