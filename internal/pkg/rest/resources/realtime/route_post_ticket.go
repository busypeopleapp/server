package realtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrations"
	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostTicket creates a single-use ticket for the caller's session,
// or for the integration whose token calls it.
func (r *Resources) HandlePostTicket(ctx context.Context, in PostTicketInput) (route.Response, error) {
	var (
		ticket  string
		expires time.Time
		err     error
	)
	if access, ok := integrations.GetAccess(ctx); ok {
		ticket, expires, err = r.realtime.CreateIntegrationTicket(ctx, module.IntegrationTicket{
			Integration: access.Integration,
			Workspace:   access.Workspace,
			Bot:         access.Bot,
			Generation:  access.Generation,
		})
	} else {
		session := authctx.GetSession(ctx)
		if session == nil {
			return route.Response{}, resterrors.NewBadAuthentication()
		}
		// The error is ignored: the kind was parsed when the session was
		// created, and an unknown one stored as `unknown`. Were it not a
		// kind still, the zero kind is not native: the Origin is checked.
		kind, _ := auth.ParseClientKind(session.ClientKind)
		ticket, expires, err = r.realtime.CreateTicket(ctx, in.User.ID(), session.ID, kind.Native())
	}
	if errors.Is(err, module.ErrDisabled) {
		return route.Response{}, resterrors.NewNoRealtime()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create realtime ticket: %w", err)
	}
	return route.Response{
		StatusCode: http.StatusCreated,
		Response:   TicketOutput{Ticket: ticket, ExpiresAt: expires},
	}, nil
}

// RegisterPostTicketRoute registers POST /tickets.
func (r *Resources) RegisterPostTicketRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/tickets",
		r.HandlePostTicket,
		route.WithResponse(
			http.StatusCreated,
			&TicketOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Realtime ticket"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a realtime ticket")),
		route.WithDescription(
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Creates a single-use ticket, valid for 30 seconds, to open the realtime WebSocket (GET /realtime?ticket=...) for the caller's session. A session of the desktop, mobile or command line app (signed in with X-BusyPeople-Client cli, desktop, android, iphone or ipad) gets a ticket whose socket needs no allowed Origin; a browser's needs one. With an integration's token, the socket receives the integration's events only. Either way, GET /realtime?ticket=...&last_event_id=... catches up from an event",
			),
		),
		route.WithAnyIntegration(),
	)
}
