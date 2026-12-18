package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteAdminMember handles an instance admin removing a member from a workspace. Idempotent.
func (r *Resources) HandleDeleteAdminMember(ctx context.Context, in AdminMemberInput) (http.Header, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	if err := r.ws.RemoveMember(
		ctx,
		in.WorkspaceID,
		in.UserID,
		&in.AuthenticatedInstanceAdmin.Session.User,
	); err != nil {
		return nil, fmt.Errorf("failed to remove member: %w", err)
	}
	return nil, nil
}

// RegisterDeleteAdminMemberRoute registers DELETE /admin/{id}/members/{user_id}.
func (r *Resources) RegisterDeleteAdminMemberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/admin/{id}/members/{user_id}",
		r.HandleDeleteAdminMember,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Member removed")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove workspace member (instance admin)")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Instance admin: remove a user from any workspace.")),
	)
}
