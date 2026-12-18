package guests

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	module "busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
)

//go:generate bptool inputs -in $GOFILE

// HandleList lists the invitations of the workspace.
func (r *Resources) HandleList(ctx context.Context, in ListInput) (route.Response, error) {
	list, total, err := r.guests.Invitations(ctx, module.InvitationsParams{
		Workspace: in.WorkspaceID, State: module.State(in.State), Limit: in.Limit(), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the invitations of a workspace: %w", err)
	}
	out := slicesteroid.Map(list, getInvitationOutput)
	resp, restErr := route.MakePaginatedResponse(ctx, ListOutput{List: out}, int64(len(out)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandleDelete revokes an invitation of the workspace.
func (r *Resources) HandleDelete(ctx context.Context, in InvitationInput) (route.Response, error) {
	err := r.guests.RevokeInvitation(ctx, in.WorkspaceID, in.ID)
	if errors.Is(err, module.ErrNoSuchInvitation) {
		return route.Response{}, resterrors.NewNotFound()
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to revoke an invitation: %w", err)
	}
	return route.Response{StatusCode: http.StatusNoContent}, nil
}

// RegisterRoutes registers the guests routes.
func (r *Resources) RegisterRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "", r.HandleList,
		route.WithPagination(),
		route.WithPaginatedResponse(&ListOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Invitations, the last first")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the workspace's guests")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The people from outside the workspace its members invited to pages and calls, the last first, for its admins. Expired and revoked invitations stay until the instance's retention.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodDelete, "/{id}", r.HandleDelete,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Revoked")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke a guest")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Revokes an invitation of the workspace, whoever sent it: its link stops working at once. Workspace admins only.",
		)),
		route.WithAllowedInReadOnly(),
	)
}
