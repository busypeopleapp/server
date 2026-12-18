package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteAdminAdmin handles an instance admin revoking workspace admin. Idempotent.
func (r *Resources) HandleDeleteAdminAdmin(ctx context.Context, in AdminMemberInput) (http.Header, error) {
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	if err := r.ws.UnsetAdmin(
		ctx,
		types.NewNullIDV7FromIDV7(&in.WorkspaceID),
		in.UserID,
		&in.AuthenticatedInstanceAdmin.Session.User,
	); err != nil {
		return nil, fmt.Errorf("failed to remove admin: %w", err)
	}
	return nil, nil
}

// RegisterDeleteAdminAdminRoute registers DELETE /admin/{id}/admins/{user_id}.
func (r *Resources) RegisterDeleteAdminAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/admin/{id}/admins/{user_id}",
		r.HandleDeleteAdminAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin revoked")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke workspace admin (instance admin)")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Instance admin: remove admin privileges from a workspace member.")),
	)
}
