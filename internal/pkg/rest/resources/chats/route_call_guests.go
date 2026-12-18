package chats

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/guestsrest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetCallGuests lists the people invited to a call by email.
func (r *Resources) HandleGetCallGuests(ctx context.Context, in CallInput) (route.Response, error) {
	list, err := r.guests.CallInvitations(
		ctx,
		in.WorkspaceID,
		in.ID,
		in.CallID,
		userActor(in.AuthenticatedWorkspaceUser),
	)
	if err != nil {
		return route.Response{}, callGuestErr(ctx, err, "list the guests of a call")
	}
	return route.Response{StatusCode: http.StatusOK, Response: callGuestsOutput(list)}, nil
}

// HandlePostCallGuests invites people to a call by email.
func (r *Resources) HandlePostCallGuests(ctx context.Context, in PostCallGuestsInput) (route.Response, error) {
	list, err := r.guests.InviteToCall(ctx, in.WorkspaceID, in.ID, in.CallID,
		userActor(in.AuthenticatedWorkspaceUser), in.Emails)
	if err != nil {
		return route.Response{}, callGuestErr(ctx, err, "invite guests to a call")
	}
	return route.Response{StatusCode: http.StatusCreated, Response: callGuestsOutput(list)}, nil
}

// HandleDeleteCallGuest revokes an invitation to a call.
func (r *Resources) HandleDeleteCallGuest(ctx context.Context, in CallGuestInput) (http.Header, error) {
	if err := r.guests.RevokeCallInvitation(ctx, in.WorkspaceID, in.ID, in.CallID,
		userActor(in.AuthenticatedWorkspaceUser), in.Invitation); err != nil {
		return nil, callGuestErr(ctx, err, "revoke a guest of a call")
	}
	return nil, nil
}

// RegisterCallGuestsRoutes registers the routes of the people invited to
// calls by email.
func (r *Resources) RegisterCallGuestsRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/calls/{call_id}/guests", gate(r, r.HandleGetCallGuests),
		route.WithResponse(http.StatusOK, &CallGuestsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The people invited")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a call's guests")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The people from outside the workspace invited to a call of a public channel by email, the last first, revoked invitations included. For who started the call.",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPost,
		"/{id}/calls/{call_id}/guests",
		gate(r, r.HandlePostCallGuests),
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusCreated,
			&CallGuestsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The invitations"),
		),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The caller did not start the call, it is not a public channel's, or guest access is off (GuestAccessDisabled)",
		)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Invite guests to a call")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Invites people from outside the workspace to a call of a public channel going on, 5 at most. Each gets a mail with a link, which works until the call ends. Inviting someone again gives them a new link, and the former one stops working. An active member's address is refused. For who started the call.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/calls/{call_id}/guests/{invitation}",
		gate(r, r.HandleDeleteCallGuest),
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a call's guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes an invitation to a call: its link stops working, and the guest leaves the call at once. For who started the call.",
		)),
		route.WithAllowedInReadOnly(),
	)
}

func callGuestsOutput(list []guests.Invitation) CallGuestsOutput {
	return CallGuestsOutput{List: slicesteroid.Map(list, guestsrest.NewInvitationOutput)}
}

// callGuestErr maps the errors of the guests of a call to REST errors.
func callGuestErr(ctx context.Context, err error, what string) error {
	if errors.Is(err, guests.ErrNoSuchInvitation) {
		return resterrors.NewNotFound()
	}
	if restErr := guestsrest.Error(ctx, err, "emails"); restErr != nil {
		return restErr
	}
	return handleErr(ctx, err, what)
}
