// Package calendars serves calendars, their events and project calendars
// over REST.
package calendars

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"go.uber.org/fx"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/viaapprest"
	"busypeople.tech/server/internal/pkg/workhours"
)

// ResourceID is the REST resource identifier for calendars.
const ResourceID = "calendars"

// Module is the fx module for the calendars resource.
var Module = fx.Module("rest/routes/calendars",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance), new(*viaapprest.Resolver)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the calendar handlers.
type Resources struct {
	calendars Calendars
	apps      Apps
	// publicURL is where the API is reached, for feed URLs.
	publicURL string
	logger    *zap.Logger
}

// New creates the calendars resource. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(c Calendars, apps Apps, cfg rest.Config, logger *zap.Logger) *Resources {
	return &Resources{
		calendars: c,
		apps:      apps,
		publicURL: cfg.PublicURL,
		logger:    log.ComponentLogger(logger, "rest", "routes", "calendars"),
	}
}

// registerRoutes registers the calendar routes, literal paths before the
// `/{id}` wildcards.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetFeedContentRoute(server)
	r.RegisterGetAppPasswordsRoute(server)
	r.RegisterPostAppPasswordRoute(server)
	r.RegisterDeleteAppPasswordRoute(server)
	r.RegisterGetCalendarsRoute(server)
	r.RegisterPostCalendarRoute(server)
	r.RegisterGetMemberCalendarsRoute(server)
	r.RegisterGetNextFreeRoute(server)
	r.RegisterGetSharedCalendarsRoute(server)
	r.RegisterGetStatsRoute(server)
	r.RegisterGetInvitationsRoute(server)
	r.RegisterGetProjectEventsRoute(server)
	r.RegisterGetProjectFeedRoute(server)
	r.RegisterPostProjectFeedRoute(server)
	r.RegisterDeleteProjectFeedRoute(server)
	r.RegisterGetEventRoute(server)
	r.RegisterPatchEventRoute(server)
	r.RegisterDeleteEventRoute(server)
	r.RegisterEventCallRoutes(server)
	r.RegisterEventCallBotsRoutes(server)
	r.RegisterPutAnswerRoute(server)
	r.RegisterDeleteAnswerRoute(server)
	r.RegisterGetCalendarRoute(server)
	r.RegisterPatchCalendarRoute(server)
	r.RegisterDeleteCalendarRoute(server)
	r.RegisterPutPrefsRoute(server)
	r.RegisterDeletePrefsRoute(server)
	r.RegisterPutSubscriptionRoute(server)
	r.RegisterDeleteSubscriptionRoute(server)
	r.RegisterGetFeedRoute(server)
	r.RegisterPostFeedRoute(server)
	r.RegisterDeleteFeedRoute(server)
	r.RegisterGetEventsRoute(server)
	r.RegisterPostEventRoute(server)
}

// actor builds the domain actor of a workspace member.
func actor(ctx context.Context, in workspace.AuthenticatedWorkspaceUser) (module.Actor, error) {
	user := in.User.ID()
	isAdmin, err := in.Workspace.IsAdmin(ctx, user)
	if err != nil {
		return module.Actor{}, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	return module.Actor{User: user, WorkspaceAdmin: isAdmin}, nil
}

// handleErr maps the calendars errors to REST errors; others are wrapped
// (500).
func handleErr(ctx context.Context, err error, what string) error {
	if restErr := calendarError(ctx, err); restErr != nil {
		return restErr
	}
	return fmt.Errorf("failed to %s: %w", what, err)
}

// calendarError maps the calendars errors to REST errors; nil for any
// other error.
func calendarError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(name, message string) *resterrors.Error {
		e := resterrors.NewInvalidRequest()
		e.FieldError(name, message)
		return e
	}
	if restErr := cmp.Or(
		exportError(ctx, err),
		freeSlotError(ctx, err),
		callError(ctx, err),
		callsrest.BotError(ctx, err),
		guestsrest.Error(ctx, err, "external_attendees"),
	); restErr != nil {
		return restErr
	}
	switch {
	case errors.Is(err, workhours.ErrOutsideWorkHours):
		return resterrors.NewOutsideWorkHours()
	case errors.Is(err, module.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("calendars are disabled in this workspace"))
	case errors.Is(err, module.ErrNoSuchCalendar):
		return resterrors.NewNotFound(loc.Get("calendar does not exist"))
	case errors.Is(err, module.ErrNoSuchEvent):
		return resterrors.NewNotFound(loc.Get("event does not exist"))
	case errors.Is(err, module.ErrNoSuchProject):
		return resterrors.NewNotFound(loc.Get("project does not exist"))
	case errors.Is(err, module.ErrNotInvited):
		return resterrors.NewForbidden(loc.Get("you are not invited to this event"))
	case errors.Is(err, module.ErrInvalidAttendees):
		return field(
			"attendees",
			loc.Get(
				"invite up to 100 people, active members of the workspace and external ones together, as the organizer, for the whole event",
			),
		)
	case errors.Is(err, module.ErrInvalidAnswer):
		return field(
			"answer",
			loc.Get("answer accepted, tentative or declined, with a comment of up to 500 characters"),
		)
	case errors.Is(err, module.ErrInvalidPeriod):
		return field("start", loc.Get("give the first day of the period: the 1st for a month, 1 January for a year"))
	case errors.Is(err, module.ErrInvalidTimeZone):
		return field("time_zone", loc.Get("give a known IANA time zone"))
	case errors.Is(err, module.ErrForbidden):
		return resterrors.NewForbidden()
	case errors.Is(err, module.ErrDefaultCalendar):
		return resterrors.NewConflict(loc.Get("a default calendar cannot be deleted"))
	case errors.Is(err, module.ErrTooManyCalendars):
		return resterrors.NewConflict(loc.Get("too many calendars: 10 per person, 100 shared per workspace"))
	case errors.Is(err, module.ErrTooManyEvents):
		return resterrors.NewConflict(loc.Get("this calendar already has 50000 events"))
	case errors.Is(err, module.ErrOverlap):
		return resterrors.NewConflict(loc.Get("this calendar already has a busy event at that time"))
	case errors.Is(err, module.ErrInvalidCalendar):
		return field(
			"name",
			loc.Get(
				"give a name of up to 100 characters, a #rrggbb color and a description of up to 1000 characters; only shared calendars have members_can_edit and no_overlap",
			),
		)
	case errors.Is(err, module.ErrInvalidRecurrence):
		return field("recurrence", loc.Get("give an RFC 5545 repeat rule, at most hourly, for a series"))
	case errors.Is(err, module.ErrInvalidOccurrence):
		return field(
			"occurrence",
			loc.Get("give the start of an occurrence of the series, and a scope of one or following"),
		)
	case errors.Is(err, module.ErrInvalidRange):
		return field("to", loc.Get("give a range of up to 366 days, ending after it starts"))
	case errors.Is(err, module.ErrInvalidEvent):
		return field(
			"title",
			loc.Get(
				"give a title of up to 200 characters, a known time zone, and an end after the start, at midnight UTC for all-day events",
			),
		)
	}
	return nil
}

// callError maps the errors of the calls of events to REST errors; nil for
// any other error.
func callError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(name, message string) *resterrors.Error {
		e := resterrors.NewInvalidRequest()
		e.FieldError(name, message)
		return e
	}
	if early, ok := errors.AsType[*module.CallNotOpenError](err); ok {
		e := resterrors.NewEventCallNotOpen()
		e.Data = &resterrors.ErrorData{OpensAt: &early.OpensAt}
		return e
	}
	switch {
	case errors.Is(err, module.ErrTooManyBots):
		e := resterrors.NewEventBotLimit()
		e.FieldError("attendees", loc.Get("invite only one bot that joins calls"))
		return e
	case errors.Is(err, module.ErrAllDayCall):
		return field("call_enabled", loc.Get("an all-day event has no call"))
	case errors.Is(err, module.ErrOccurrenceCall):
		return field("call_enabled", loc.Get("turn the call on or off for the whole series"))
	case errors.Is(err, module.ErrCallsDisabled):
		return field("call_enabled", loc.Get("calls need chats, which are disabled in this workspace"))
	case errors.Is(err, module.ErrNoEventCall):
		return resterrors.NewNotFound(loc.Get("this event has no call"))
	case errors.Is(err, module.ErrCallOver):
		return resterrors.NewEventCallOver()
	case errors.Is(err, chats.ErrNoSuchCall):
		return resterrors.NewNotFound(loc.Get("call does not exist"))
	case errors.Is(err, chats.ErrCallEnded):
		return resterrors.NewConflict(loc.Get("this call has ended"))
	case errors.Is(err, chats.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("chats are disabled in this workspace"))
	case errors.Is(err, chats.ErrCallQuota):
		return resterrors.NewPlanQuota(loc.Get("the workspace used up its call hours for this month"))
	case errors.Is(err, chats.ErrNoMediaServer):
		return resterrors.NewNoMediaServer()
	case errors.Is(err, chats.ErrCallFull):
		return resterrors.NewConflict(loc.Get("this call already has as many people as the workspace allows"))
	}
	return nil
}

// exportError maps the errors of feeds and app passwords to REST errors;
// nil for any other error.
func exportError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrNotInPlan):
		return resterrors.NewPlanLimit(loc.Get("external calendar sync is not in the workspace's plan"))
	case errors.Is(err, module.ErrSyncDisabled):
		return resterrors.NewForbidden(loc.Get("external calendar sync is disabled in this workspace"))
	case errors.Is(err, module.ErrNoSuchAppPassword):
		return resterrors.NewNotFound(loc.Get("app password does not exist"))
	case errors.Is(err, module.ErrTooManyAppPasswords):
		return resterrors.NewConflict(loc.Get("too many app passwords: 20 per person"))
	case errors.Is(err, module.ErrInvalidAppPassword):
		e := resterrors.NewInvalidRequest()
		e.FieldError("name", loc.Get("give a name of up to 100 characters"))
		return e
	case errors.Is(err, module.ErrNoSuchFeed):
		return resterrors.NewNotFound(loc.Get("feed does not exist"))
	}
	return nil
}

// freeSlotError maps the errors of a free slot search to REST errors; nil
// for any other error.
func freeSlotError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	field := func(name, message string) *resterrors.Error {
		e := resterrors.NewInvalidRequest()
		e.FieldError(name, message)
		return e
	}
	switch {
	case errors.Is(err, module.ErrNoSuchMember):
		return resterrors.NewNotFound(loc.Get("member does not exist"))
	case errors.Is(err, module.ErrInvalidDuration):
		return field("duration", loc.Get("give a length of 5 to 1440 minutes, a multiple of 5"))
	case errors.Is(err, module.ErrInvalidFrom):
		return field("from", loc.Get("give a start within a year of now"))
	}
	return nil
}
