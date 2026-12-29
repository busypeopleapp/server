// Package guest serves, over REST, what people without an account in a
// workspace were invited to by email. See README.md.
package guest

import (
	"context"
	"errors"
	"fmt"
	"math"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// ResourceID is the REST resource identifier for guests.
const ResourceID = "guest"

// Module is the fx module for the guest resource.
var Module = fx.Module("rest/routes/guest",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*calendars.Instance), new(*guests.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the guest handlers.
type Resources struct {
	calendars Calendars
	guests    Guests
	logger    *zap.Logger
}

// New creates the guest resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(c Calendars, g Guests, logger *zap.Logger) *Resources {
	return &Resources{calendars: c, guests: g, logger: log.ComponentLogger(logger, "rest", "routes", "guest")}
}

// registerRoutes registers the guest routes.
func registerRoutes(r *Resources, server *rest.Server) {
	// All links share the same URLs, their token being in a header, and
	// the access of guests may end at any time.
	server.NoStore(ResourceID)
	r.RegisterGetEventRoute(server)
	r.RegisterPutEventAnswerRoute(server)
	r.RegisterGetInvitationRoute(server)
	r.RegisterPostCodeRoute(server)
	r.RegisterPostSessionRoute(server)
	r.RegisterGetSessionRoute(server)
	r.RegisterPatchSessionRoute(server)
	r.RegisterGetPageRoute(server)
	r.RegisterGetPageVersionRoute(server)
	r.RegisterGetPageFileRoute(server)
	r.RegisterPutPageApprovalRoute(server)
	r.RegisterCallRoutes(server)
	r.RegisterCallBotsRoutes(server)
}

// handleErr maps the errors of the links to REST errors; others are
// wrapped (500).
func handleErr(err error, what string) error {
	switch {
	case errors.Is(err, calendars.ErrNoSuchLink):
		return resterrors.NewGuestLinkInvalid()
	case errors.Is(err, calendars.ErrLinkUnavailable):
		return resterrors.NewGuestLinkUnavailable()
	case errors.Is(err, calendars.ErrEventChanged):
		return resterrors.NewEventChanged()
	case errors.Is(err, calendars.ErrNotAnswerable):
		return resterrors.NewEventClosed()
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}

// handleGuestErr maps the errors of guests to REST errors; others are
// wrapped (500).
func handleGuestErr(ctx context.Context, err error, what string) error {
	if invalid, ok := errors.AsType[*guests.InvalidCodeError](err); ok {
		return resterrors.NewGuestCodeInvalid().WithAttemptsLeft(invalid.AttemptsLeft)
	}
	if soon, ok := errors.AsType[*guests.CodeTooSoonError](err); ok {
		return resterrors.NewRateLimit().WithRetryIn(int(math.Ceil(soon.RetryIn.Seconds())))
	}
	if callErr := callError(ctx, err); callErr != nil {
		return callErr
	}
	switch {
	case errors.Is(err, guests.ErrNoSuchLink):
		return resterrors.NewGuestLinkInvalid()
	case errors.Is(err, guests.ErrLinkUnavailable):
		return resterrors.NewGuestLinkUnavailable()
	case errors.Is(err, guests.ErrInvitationExpired):
		return resterrors.NewGuestInvitationExpired()
	case errors.Is(err, guests.ErrInvitationRevoked):
		return resterrors.NewGuestInvitationRevoked()
	case errors.Is(err, guests.ErrCodeExpired):
		return resterrors.NewGuestCodeExpired()
	case errors.Is(err, guests.ErrTooManyAttempts):
		return resterrors.NewGuestCodeTooManyAttempts()
	case errors.Is(err, guests.ErrCannotApprove):
		return resterrors.NewGuestCannotApprove()
	case errors.Is(err, guests.ErrPageChanged):
		return resterrors.NewPageChanged()
	case errors.Is(err, guests.ErrInvalidNote):
		invalid := resterrors.NewInvalidRequest()
		invalid.FieldError("note", locale.Get(ctx).Get("enter a note of up to 1000 characters"))
		return invalid
	case errors.Is(err, guests.ErrNoteRequired):
		invalid := resterrors.NewInvalidRequest()
		invalid.FieldError("note", locale.Get(ctx).Get("tell what should change"))
		return invalid
	case errors.Is(err, guests.ErrNoSuchFile):
		return resterrors.NewNotFound()
	case errors.Is(err, guests.ErrNoSuchSession):
		return resterrors.NewGuestSessionInvalid()
	case errors.Is(err, guests.ErrInvalidName):
		invalid := resterrors.NewInvalidRequest()
		invalid.FieldError("name", locale.Get(ctx).Get("enter a name of up to 100 characters"))
		return invalid
	}
	if restErr := guestsrest.Error(ctx, err, "email"); restErr != nil {
		return restErr
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}

// callError maps the errors of calls guests join to REST errors; nil for
// any other error.
func callError(ctx context.Context, err error) error {
	if early, ok := errors.AsType[*guests.CallNotOpenError](err); ok {
		e := resterrors.NewEventCallNotOpen()
		e.Data = &resterrors.ErrorData{OpensAt: early.OpensAt}
		return e
	}
	switch {
	case errors.Is(err, guests.ErrCallEnded), errors.Is(err, chats.ErrCallEnded):
		return resterrors.NewGuestCallEnded()
	case errors.Is(err, chats.ErrNobodyInCall):
		return resterrors.NewGuestCallWaiting()
	case errors.Is(err, chats.ErrNoMediaServer):
		return resterrors.NewNoMediaServer()
	case errors.Is(err, chats.ErrCallFull):
		return resterrors.NewGuestCallFull()
	case errors.Is(err, guests.ErrCannotJoinCall), errors.Is(err, chats.ErrCallQuota):
		return resterrors.NewGuestLinkUnavailable()
	case errors.Is(err, chats.ErrInvalidDevice):
		invalid := resterrors.NewInvalidRequest()
		invalid.FieldError("device", locale.Get(ctx).Get("give a device identifier of up to 64 characters"))
		return invalid
	}
	if restErr := callsrest.ConsentError(ctx, err); restErr != nil {
		return restErr
	}
	return nil
}
