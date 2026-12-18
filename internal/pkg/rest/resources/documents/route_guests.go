package documents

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
)

//go:generate bptool inputs -in $GOFILE

// HandleGetGuests lists the people invited to a page by email.
func (r *Resources) HandleGetGuests(ctx context.Context, in DocumentInput) (route.Response, error) {
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.guests.PageInvitations(ctx, in.WorkspaceID, in.DocumentID, viewer)
	if err != nil {
		return route.Response{}, guestError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getGuestsOutput(list)}, nil
}

// HandlePostGuests invites people to a page by email.
func (r *Resources) HandlePostGuests(ctx context.Context, in PostGuestsInput) (route.Response, error) {
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.guests.InviteToPage(ctx, in.WorkspaceID, in.DocumentID, viewer, in.Emails,
		in.CanApprove == nil || *in.CanApprove)
	if err != nil {
		return route.Response{}, guestError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getGuestsOutput(list)}, nil
}

// HandleDeleteGuest revokes an invitation to a page.
func (r *Resources) HandleDeleteGuest(ctx context.Context, in GuestInput) (route.Response, error) {
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	if err = r.guests.RevokePageInvitation(ctx, in.WorkspaceID, in.DocumentID, viewer, in.ID); err != nil {
		return route.Response{}, guestError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusNoContent}, nil
}

// RegisterGuestRoutes registers the routes of the people invited to pages.
func (r *Resources) RegisterGuestRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/guests", r.HandleGetGuests,
		route.WithResponse(http.StatusOK, &GuestsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The people invited")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List a page's guests")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The people from outside the workspace invited to a page by email, the last first, revoked and expired invitations included until the instance's retention. Needs the manage level.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/guests", r.HandlePostGuests,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &GuestsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The invitations")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"The caller does not manage the page, or guest access is off (GuestAccessDisabled)")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Invite guests to a page")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Invites people from outside the workspace to read a page, and to approve it unless can_approve is false. Each gets a mail with a link, which works for the workspace's guests.invitation_days. Inviting someone again gives them a new link, and the former one stops working. An active member's address is refused. Needs the manage level.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodDelete, "/{document_id}/guests/{id}", r.HandleDeleteGuest,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a page's guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes an invitation to a page: its link stops working at once. Needs the manage level.",
		)),
		route.WithAllowedInReadOnly(),
	)
}

// guestError maps the errors of the guests of a page to REST errors.
func guestError(ctx context.Context, err error) error {
	if errors.Is(err, guests.ErrNoSuchInvitation) {
		return resterrors.NewNotFound()
	}
	if restErr := guestsrest.Error(ctx, err, "emails"); restErr != nil {
		return restErr
	}
	return documentError(ctx, err)
}
