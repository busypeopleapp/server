package guest

import (
	"context"
	"errors"
	"math"
	"net/http"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetEvent reads the event of an answer link.
func (r *Resources) HandleGetEvent(ctx context.Context, in LinkInput) (route.Response, error) {
	e, err := r.calendars.EventByLink(ctx, in.Link)
	if err != nil {
		return route.Response{}, handleErr(err, "read an event by link")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getEventOutput(e)}, nil
}

// HandlePutEventAnswer answers the event of an answer link.
func (r *Resources) HandlePutEventAnswer(ctx context.Context, in PutEventAnswerInput) (route.Response, error) {
	if *in.Revision > math.MaxInt32 {
		return route.Response{}, resterrors.NewEventChanged()
	}
	e, err := r.calendars.AnswerByLink(ctx, in.Link, repository.CalendarAnswer(in.Answer), in.Comment,
		int32(*in.Revision))
	if errors.Is(err, calendars.ErrInvalidAnswer) {
		invalid := resterrors.NewInvalidRequest()
		invalid.FieldError("answer", locale.Get(ctx).Get(
			"answer accepted, tentative or declined, with a comment of up to 500 characters"))
		return route.Response{}, invalid
	}
	if err != nil {
		return route.Response{}, handleErr(err, "answer an event by link")
	}
	return route.Response{StatusCode: http.StatusOK, Response: getEventOutput(e)}, nil
}

// RegisterGetEventRoute registers GET /event.
func (r *Resources) RegisterGetEventRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/event", r.HandleGetEvent,
		route.WithResponse(http.StatusOK, &EventOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The event")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an event invited to by email")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Reads the event of an answer link, for someone invited by email, without an account. Reading it answers nothing. 404 GuestLinkInvalid for an unknown link, 403 GuestLinkUnavailable when the workspace is locked or its calendars are off.",
		)),
		route.WithRatelimitAnonymous(60),
	)
}

// RegisterPutEventAnswerRoute registers PUT /event/answer.
func (r *Resources) RegisterPutEventAnswerRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/event/answer", r.HandlePutEventAnswer,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &EventOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The event")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Answer an event invited to by email")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Answers all of the event of an answer link, again as many times as needed. 409 EventChanged when the event changed since revision was read: read it again; 409 EventClosed when it is cancelled, over, or in a read-only workspace.",
		)),
		route.WithRatelimitAnonymous(30),
	)
}
