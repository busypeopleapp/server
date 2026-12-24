package calendars

import (
	"cmp"
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetEventCall reads the call of an event.
func (r *Resources) HandleGetEventCall(ctx context.Context, in EventCallInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	c, err := r.calendars.EventCall(ctx, in.WorkspaceID, in.ID, in.Occurrence, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read the call of an event")
	}
	out := EventCallOutput{State: string(c.State), OpensAt: c.OpensAt, ClosesAt: c.ClosesAt}
	if c.Call != nil {
		out.Call = new(callsrest.NewCallOutput(*c.Call))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostEventCall starts the call of an event, or joins it.
func (r *Resources) HandlePostEventCall(ctx context.Context, in PostEventCallInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	kind := cmp.Or(repository.ChatCallKind(in.Kind), repository.ChatCallKindVideo)
	access, err := r.calendars.StartCall(ctx, in.WorkspaceID, in.ID, in.Occurrence, kind, in.Device, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "start the call of an event")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewCallAccessOutput(access)}, nil
}

// HandlePostJoinEventCall joins the call going on of an event.
func (r *Resources) HandlePostJoinEventCall(ctx context.Context, in EventCallDeviceInput) (route.Response, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	access, err := r.calendars.JoinCall(ctx, in.WorkspaceID, in.ID, in.Occurrence, in.Device, a)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "join the call of an event")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewCallAccessOutput(access)}, nil
}

// HandlePostLeaveEventCall leaves the call of an event.
func (r *Resources) HandlePostLeaveEventCall(ctx context.Context, in EventCallDeviceInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.LeaveCall(ctx, in.WorkspaceID, in.ID, in.Occurrence, in.Device, a); err != nil {
		return nil, handleErr(ctx, err, "leave the call of an event")
	}
	return nil, nil
}

// HandlePostEndEventCall ends the call of an event for everyone.
func (r *Resources) HandlePostEndEventCall(ctx context.Context, in EventCallInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.calendars.EndCall(ctx, in.WorkspaceID, in.ID, in.Occurrence, a); err != nil {
		return nil, handleErr(ctx, err, "end the call of an event")
	}
	return nil, nil
}

// RegisterEventCallRoutes registers the routes of the calls of events.
func (r *Resources) RegisterEventCallRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	notInvited := route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"The caller neither created the event nor is invited to it, or chats are off in the workspace",
	))
	closed := route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"The call is not open yet (EventCallNotOpen, with data.opens_at), or is full",
	))
	over := route.WithResponse(http.StatusGone, &resterrors.Error{}, loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"The call takes nobody any more (EventCallOver)",
	))
	unavailable := route.WithResponse(http.StatusServiceUnavailable, &resterrors.Error{}, loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"No media server can carry the call for now (NoMediaServer)",
	))
	access := route.WithResponse(http.StatusOK, &callsrest.CallAccessOutput{}, loc.GetD(
		route.SPECS_DOC_DOMAIN,
		"The call and how to reach its media server",
	))
	rest.AddRoute(s, ResourceID, http.MethodGet, "/events/{id}/call", r.HandleGetEventCall,
		route.WithResponse(http.StatusOK, &EventCallOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The event's call")),
		notInvited,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The call of an event, or of an occurrence of a series: where it stands and who is in it, for the creator and the attendees. Read it again on the live events event.call_started, event.call_updated and event.call_ended. 404 when the event has no call or is cancelled.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/events/{id}/call", r.HandlePostEventCall,
		route.WithDecodeBody(), access, notInvited, closed, over, unavailable,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Start an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Starts the call of an event, or joins the one going on, from 15 minutes before the start to 12 hours after the end. For its creator and its attendees.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/events/{id}/call/join", r.HandlePostJoinEventCall,
		route.WithDecodeBody(), access, notInvited, closed, over, unavailable,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Join an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Joins the call going on of an event, and gives a new token to a device already in it; 404 without one",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/events/{id}/call/leave", r.HandlePostLeaveEventCall,
		route.WithDecodeBody(), notInvited,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Left")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Leave an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes a device leave the call of an event, which ends when no member is left in it",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/events/{id}/call/end", r.HandlePostEndEventCall,
		notInvited,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Ended")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "End an event's call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends the call of an event for everyone. For who started it and the creator of the event.",
		)),
	)
}
