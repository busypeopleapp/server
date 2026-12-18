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

// HandlePutAdmin handles promoting a member to workspace admin. Idempotent.
// Returns InvalidRequest if the user is not a member of the workspace.
func (r *Resources) HandlePutAdmin(ctx context.Context, in MemberInput) (http.Header, error) {
	return r.grantAdmin(ctx, in.WorkspaceID, in.UserID, in.AuthenticatedWorkspaceAdmin.Session.User)
}

// RegisterPutAdminRoute registers PUT /admins/{user_id}.
func (r *Resources) RegisterPutAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodPut, "/admins/{user_id}",
		r.HandlePutAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin granted")),
		route.WithResponse(http.StatusBadRequest, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "User is not a member of the workspace")),
		managedByIntegrationResponse(),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Grant workspace admin")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Promote a workspace member to admin. The user must already be a member.")),
	)
}
