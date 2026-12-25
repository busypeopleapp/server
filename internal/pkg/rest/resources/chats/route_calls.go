package chats

import (
	"context"
	"errors"
	"net/http"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/callsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCalls lists the calls of a chat.
func (r *Resources) HandleGetCalls(ctx context.Context, in GetCallsInput) (route.Response, error) {
	calls, err := r.chats.Calls(
		ctx,
		in.WorkspaceID,
		in.ID,
		userActor(in.AuthenticatedWorkspaceUser),
		in.Offset,
		in.Limit,
	)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "list calls")
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   CallsOutput{List: slicesteroid.Map(calls, callsrest.NewCallOutput)},
	}, nil
}

// HandleGetCurrentCall returns the call going on in a chat, or no content
// without one.
func (r *Resources) HandleGetCurrentCall(ctx context.Context, in GetChatInput) (route.Response, error) {
	call, err := r.chats.OngoingCall(ctx, in.WorkspaceID, in.ID, userActor(in.AuthenticatedWorkspaceUser))
	if errors.Is(err, module.ErrNoSuchCall) {
		return route.Response{StatusCode: http.StatusNoContent}, nil
	}
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "read the ongoing call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewCallOutput(call)}, nil
}

// HandlePostCall starts a call, or joins the one going on.
func (r *Resources) HandlePostCall(ctx context.Context, in PostCallInput) (route.Response, error) {
	access, err := r.chats.StartCall(
		ctx,
		in.WorkspaceID,
		in.ID,
		repository.ChatCallKind(in.Kind),
		in.Device,
		userActor(in.AuthenticatedWorkspaceUser),
	)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "start call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewCallAccessOutput(access)}, nil
}

// HandlePostJoinCall joins a call.
func (r *Resources) HandlePostJoinCall(ctx context.Context, in CallDeviceInput) (route.Response, error) {
	access, err := r.chats.JoinCall(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.CallID,
		in.Device,
		userActor(in.AuthenticatedWorkspaceUser),
	)
	if err != nil {
		return route.Response{}, handleErr(ctx, err, "join call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callsrest.NewCallAccessOutput(access)}, nil
}

// HandlePostLeaveCall leaves a call.
func (r *Resources) HandlePostLeaveCall(ctx context.Context, in CallDeviceInput) (http.Header, error) {
	if err := r.chats.LeaveCall(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.CallID,
		in.Device,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "leave call")
	}
	return nil, nil
}

// HandlePostDeclineCall declines a ringing call.
func (r *Resources) HandlePostDeclineCall(ctx context.Context, in CallInput) (http.Header, error) {
	if err := r.chats.DeclineCall(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.CallID,
		userActor(in.AuthenticatedWorkspaceUser),
	); err != nil {
		return nil, handleErr(ctx, err, "decline call")
	}
	return nil, nil
}

// HandlePostEndCall ends a call for everyone.
func (r *Resources) HandlePostEndCall(ctx context.Context, in CallInput) (http.Header, error) {
	a, err := actor(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return nil, err
	}
	if err = r.chats.EndCall(ctx, in.WorkspaceID, in.ID, in.CallID, a); err != nil {
		return nil, handleErr(ctx, err, "end call")
	}
	return nil, nil
}

// RegisterGetCallsRoute registers GET /{id}/calls.
func (r *Resources) RegisterGetCallsRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/calls", gate(r, r.HandleGetCalls),
		route.WithResponse(http.StatusOK, &CallsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Calls")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List calls")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the calls of a chat, most recent first, with who took part. Members, and anyone in the workspace for a public channel but those banned from it.",
		)),
	)
}

// RegisterGetCurrentCallRoute registers GET /{id}/calls/current.
func (r *Resources) RegisterGetCurrentCallRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/calls/current",
		gate(r, r.HandleGetCurrentCall),
		route.WithResponse(
			http.StatusOK,
			&callsrest.CallOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The ongoing call"),
		),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "No call going on")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Read the ongoing call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the call going on in a chat, 204 without one. Members, and anyone in the workspace for a public channel but those banned from it.",
		)),
	)
}

// RegisterPostCallRoute registers POST /{id}/calls.
func (r *Resources) RegisterPostCallRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/calls",
		gate(r, r.HandlePostCall),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&callsrest.CallAccessOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The call and how to join it"),
		),
		route.WithResponse(http.StatusServiceUnavailable, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"No media server can carry the call for now (NoMediaServer)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Start a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Starts a call in a chat, or joins the one going on, with a device of the caller, and returns the media server token and STUN/TURN servers. Direct chats and groups ring their members; channels and topics have huddles. Not in private chats.",
		)),
	)
}

// RegisterPostJoinCallRoute registers POST /{id}/calls/{call_id}/join.
func (r *Resources) RegisterPostJoinCallRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/calls/{call_id}/join",
		gate(r, r.HandlePostJoinCall),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&callsrest.CallAccessOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The call and how to join it"),
		),
		route.WithResponse(http.StatusServiceUnavailable, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"No media server can carry the call for now (NoMediaServer)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Join a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Joins an ongoing call with a device of the caller, within the workspace's call size, and returns the media server token and STUN/TURN servers",
		)),
	)
}

// RegisterPostLeaveCallRoute registers POST /{id}/calls/{call_id}/leave.
func (r *Resources) RegisterPostLeaveCallRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/{id}/calls/{call_id}/leave", gate(r, r.HandlePostLeaveCall),
		route.WithDecodeBody(),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Left")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Leave a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Makes a device of the caller leave a call; the call ends when nobody is left",
		)),
	)
}

// RegisterPostDeclineCallRoute registers POST /{id}/calls/{call_id}/decline.
func (r *Resources) RegisterPostDeclineCallRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/calls/{call_id}/decline",
		gate(r, r.HandlePostDeclineCall),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Declined")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Decline a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Tells the members the caller declines a ringing call; in a direct chat, the call ends",
		)),
	)
}

// RegisterPostEndCallRoute registers POST /{id}/calls/{call_id}/end.
func (r *Resources) RegisterPostEndCallRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPost, "/{id}/calls/{call_id}/end", gate(r, r.HandlePostEndCall),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Ended")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "End a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Ends a call for everyone: who started it, the chat's admins and workspace admins can",
		)),
	)
}
