// Package callbots serves, over REST, the calls the bots of integrations are
// invited to: joining them, leaving them, and what they are about. See
// README.md.
package callbots

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/fx"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// ResourceID is the REST resource identifier of the bots in calls.
const ResourceID = "calls"

// Module is the fx module of the bots in calls resource.
var Module = fx.Module("rest/routes/callbots",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*chats.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the handlers.
type Resources struct {
	chats Chats
}

// New creates the resource. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(c Chats) *Resources {
	return &Resources{chats: c}
}

func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterRoutes(server)
}

// handleErr maps the errors of the bots in calls to REST errors; others are
// wrapped (500).
func handleErr(ctx context.Context, err error, what string) error {
	loc := locale.Get(ctx)
	if invalid, ok := errors.AsType[*chats.InvalidBotTextsError](err); ok {
		return resterrors.NewInvalidRequest(invalid.Problems...)
	}
	switch {
	case errors.Is(err, chats.ErrNoSuchBot), errors.Is(err, chats.ErrNoSuchCall), errors.Is(err, chats.ErrNoSuchChat):
		return resterrors.NewNotFound(loc.Get("the bot was not invited to this call"))
	case errors.Is(err, chats.ErrBotInvitationExpired):
		return resterrors.NewBotInvitationExpired()
	case errors.Is(err, chats.ErrBotGone), errors.Is(err, chats.ErrCallEnded):
		return resterrors.NewGone(loc.Get("the bot left the call, or it ended"))
	case errors.Is(err, chats.ErrBotNotAllowedInCall):
		return resterrors.NewBotNotAllowedInThisCall()
	case errors.Is(err, chats.ErrBotTextsChanged):
		return resterrors.NewConflict(loc.Get("the reason and the privacy link cannot change during a call"))
	case errors.Is(err, chats.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("chats are disabled in this workspace"))
	case errors.Is(err, chats.ErrCallQuota):
		return resterrors.NewPlanQuota(loc.Get("the workspace used up its call hours for this month"))
	case errors.Is(err, chats.ErrNoMediaServer):
		return resterrors.NewNoMediaServer()
	case errors.Is(err, chats.ErrInvalidDevice):
		e := resterrors.NewInvalidRequest()
		e.FieldError("device", loc.Get("give a device identifier of up to 64 characters"))
		return e
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}
