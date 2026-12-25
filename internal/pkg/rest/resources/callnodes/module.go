// Package callnodes handles the routes of the call nodes (SFU and TURN
// servers) and of the keys of the calls, for instance admins.
package callnodes

import (
	"context"
	"errors"
	"strings"

	"go.uber.org/fx"

	module "busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// ResourceID is the REST resource identifier of the call nodes.
const ResourceID = "calls"

// The input fields with several errors.
const (
	fieldURL      = "url"
	fieldTURNURLs = "turn_urls"
)

// Module is the fx module of the call nodes resource.
var Module = fx.Module("rest/routes/callnodes",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance), new(*module.Control)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the call nodes handlers.
type Resources struct {
	nodes      CallNodes
	control    Control
	controlURL string
}

// New creates the call nodes resource. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(nodes CallNodes, control Control, cfg rest.Config) *Resources {
	return &Resources{nodes: nodes, control: control, controlURL: strings.TrimSuffix(cfg.PublicURL, "/")}
}

// registerRoutes registers the routes: the literal paths before `/{id}`.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetKeysRoute(server)
	r.RegisterPostRotateRoute(server)
	r.RegisterGetRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterGetByIDRoute(server)
	r.RegisterPatchRoute(server)
	r.RegisterDeleteRoute(server)
	r.RegisterPostKeyRoute(server)
	r.RegisterControlRoute(server)
}

// restError is the REST error of what the call nodes refuse; other errors
// are returned as they are.
func restError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	if inUse, ok := errors.AsType[module.InUseError](err); ok {
		return resterrors.New(resterrors.CallNodeInUse).WithCallLoad(inUse.Calls, inUse.Devices, inUse.Relays)
	}
	switch {
	case errors.Is(err, module.ErrNoSuchNode):
		return resterrors.NewNotFound(loc.Get("this call server does not exist"))
	case errors.Is(err, module.ErrUsedName):
		e := resterrors.New(resterrors.CallNodeNameUsed)
		e.FieldError("name", loc.Get("another call server has this name"))
		return e
	case errors.Is(err, module.ErrEmbedded):
		return resterrors.New(resterrors.CallNodeEmbedded)
	case errors.Is(err, module.ErrTURNSecretSet):
		return resterrors.New(resterrors.CallTurnSecretSet)
	case errors.Is(err, module.ErrKeyRotating):
		return resterrors.New(resterrors.CallKeyRotating)
	}
	return fieldErrors(ctx, err)
}

// fieldErrors is the REST error of the invalid fields of a node, or the
// error itself when it is about none.
func fieldErrors(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	e := resterrors.New(resterrors.InvalidRequest, loc.Get("failed to validate values"))
	for _, f := range []struct {
		err            error
		field, message string
	}{
		{module.ErrInvalidKind, "kind", loc.Get("choose sfu or turn")},
		{module.ErrInvalidName, "name", loc.Get("give a name of up to 128 characters")},
		{module.ErrInvalidRegion, "region", loc.Get("give a region of up to 64 characters")},
		{module.ErrInvalidCapacity, "capacity", loc.Get("give a capacity between 1 and 100,000")},
		{module.ErrInvalidState, "state", loc.Get("choose active or draining")},
		{module.ErrMissingURL, fieldURL, loc.Get("an SFU needs its signaling address")},
		{module.ErrInvalidURL, fieldURL, loc.Get("give an address that starts with wss:// or ws://")},
		{module.ErrURLNotAllowed, fieldURL, loc.Get("a TURN server has no signaling address")},
		{module.ErrMissingTURNURLs, fieldTURNURLs, loc.Get("a TURN server needs its addresses")},
		{module.ErrInvalidTURNURLs, fieldTURNURLs, loc.Get("give up to 8 addresses that start with turn: or turns:")},
		{module.ErrTURNURLsNotAllowed, fieldTURNURLs, loc.Get("an SFU has no TURN addresses")},
	} {
		if errors.Is(err, f.err) {
			e.FieldError(f.field, f.message)
		}
	}
	if len(e.Fields) == 0 {
		return err
	}
	return e
}
