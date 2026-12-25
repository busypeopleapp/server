// Package sfu serves the signaling socket of the SFU embedded in the API
// server (SFU_EMBEDDED), at /sfu.
package sfu

import (
	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/rest"
	module "busypeople.tech/server/internal/pkg/sfu"
	"busypeople.tech/server/internal/pkg/sfu/embedded"
)

// ResourceID is the REST resource identifier of the embedded SFU; its
// socket is served at [embedded.Path].
const ResourceID = embedded.ResourceID

// Module is the fx module of the embedded SFU resource.
var Module = fx.Module("rest/routes/sfu",
	fx.Provide(fx.Annotate(New, fx.From(new(*module.Instance)))),
	fx.Invoke(registerRoutes),
)

// Resources holds the embedded SFU.
type Resources struct {
	sfu SFU
}

// New creates the embedded SFU resource.
func New(sfu SFU) *Resources {
	return &Resources{sfu: sfu}
}

func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterSocketRoute(server)
}
