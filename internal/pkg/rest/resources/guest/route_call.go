package guest

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCall reads the call of a link.
func (r *Resources) HandleGetCall(ctx context.Context, in SessionInput) (route.Response, error) {
	c, err := r.guests.Call(ctx, in.Link, in.GuestSession)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "read a call")
	}
	out := CallOutput{State: string(c.State), OpensAt: c.OpensAt}
	if c.Call != nil {
		out.Call = new(callsrest.NewCallOutput(*c.Call))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostJoinCall lets a device of a guest in the call of a link.
func (r *Resources) HandlePostJoinCall(ctx context.Context, in CallDeviceInput) (route.Response, error) {
	access, err := r.guests.JoinCall(ctx, in.Link, in.GuestSession, in.Device)
	if err != nil {
		return route.Response{}, handleGuestErr(ctx, err, "join a call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewCallAccessOutput(access)}, nil
}

// HandlePostLeaveCall makes a device of a guest leave the call of a link.
func (r *Resources) HandlePostLeaveCall(ctx context.Context, in CallDeviceInput) (http.Header, error) {
	if err := r.guests.LeaveCall(ctx, in.Link, in.GuestSession, in.Device); err != nil {
		return nil, handleGuestErr(ctx, err, "leave a call")
	}
	return nil, nil
}

// RegisterCallRoutes registers the routes of the calls guests join.
func (r *Resources) RegisterCallRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/call", r.HandleGetCall,
		route.WithResponse(http.StatusOK, &CallOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The call")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read a call as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The call of a link, whether the guest may join it, and who is in it now, all of them named. The link of a series opens the call going on, else that of the last occurrence started, until 12 hours after its end. Read it again while waiting, and when someone joins.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(120),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/call/join", r.HandlePostJoinCall,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &callsrest.CallAccessOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The call and how to join it")),
		route.WithResponse(http.StatusServiceUnavailable, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"No media server can carry the call for now (NoMediaServer)",
		)),
		route.WithResponse(http.StatusConflict, resterrors.NewGuestCallWaiting(), loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Nobody from the workspace is in the call yet (GuestCallWaiting), it is full (GuestCallFull), or the event did not start yet (EventCallNotOpen, with data.opens_at)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Join a call as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Joins the call of a link with a device, once someone from the workspace is in it, and returns the media server token, which lasts 10 minutes, and the STUN/TURN servers. Join again for the next token. The guest must have given their name. The media server closes their socket with 4403 when they lose access.",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(30),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/call/leave", r.HandlePostLeaveCall,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Left")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Leave a call as a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes a device of the guest leave the call, which goes on",
		)),
		withSessionErrors(),
		route.WithRatelimitAnonymous(30),
	)
}
