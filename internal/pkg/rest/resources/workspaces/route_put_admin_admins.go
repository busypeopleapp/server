package workspaces

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutAdminAdmin handles an instance admin promoting a member to workspace admin. Idempotent.
func (r *Resources) HandlePutAdminAdmin(ctx context.Context, in AdminMemberInput) (http.Header, error) {
	return r.grantAdmin(ctx, in.WorkspaceID, in.UserID, in.AuthenticatedInstanceAdmin.Session.User)
}

// RegisterPutAdminAdminRoute registers PUT /admin/{id}/admins/{user_id}.
func (r *Resources) RegisterPutAdminAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodPut, "/admin/{id}/admins/{user_id}",
		r.HandlePutAdminAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin granted")),
		route.WithResponse(http.StatusBadRequest, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User is not a member of the workspace")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Grant workspace admin (instance admin)")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Instance admin: promote a workspace member to admin. The user must already be a member.")),
	)
}
