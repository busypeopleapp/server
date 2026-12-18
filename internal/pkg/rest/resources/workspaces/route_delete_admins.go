package workspaces

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteAdmin handles removing admin from a workspace member.
// Idempotent. Admins cannot revoke their own rights, so a workspace
// always keeps an admin.
func (r *Resources) HandleDeleteAdmin(ctx context.Context, in MemberInput) (http.Header, error) {
	if in.UserID == in.Session.User {
		return nil, resterrors.NewSelfAdmin()
	}
	if err := r.refuseBot(ctx, in.UserID); err != nil {
		return nil, err
	}
	if err := r.ws.UnsetAdmin(
		ctx,
		types.NewNullIDV7FromIDV7(&in.WorkspaceID),
		in.UserID,
		&in.Session.User,
	); err != nil {
		return nil, fmt.Errorf("failed to remove admin: %w", err)
	}
	return nil, nil
}

// RegisterDeleteAdminRoute registers DELETE /admins/{user_id}.
func (r *Resources) RegisterDeleteAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/admins/{user_id}",
		r.HandleDeleteAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin revoked")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Admins cannot revoke their own admin rights (SelfAdmin), or the user is an integration's bot (ManagedByIntegration)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke workspace admin")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Remove admin privileges from a workspace member. Admins cannot revoke their own.")),
	)
}
