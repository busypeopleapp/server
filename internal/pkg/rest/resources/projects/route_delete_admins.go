package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteAdmin handles revoking admin from a project member. Idempotent.
// Authorization: project admin or workspace admin.
func (r *Resources) HandleDeleteAdmin(ctx context.Context, in MemberInput) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}

	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}

	if err := r.projects.UnsetAdmin(ctx, p.ID(), in.UserID, authctx.GetUserID(ctx)); err != nil {
		return nil, r.memberChangeError(ctx, err, "revoke project admin")
	}
	return nil, nil
}

// RegisterDeleteAdminRoute registers DELETE /{id}/admins/{user_id}.
func (r *Resources) RegisterDeleteAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/{id}/admins/{user_id}",
		r.HandleDeleteAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin revoked")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a project admin nor a workspace admin")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The admin right comes from the project group (ProjectAdminInherited)")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke project admin")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Remove admin privileges from a project member.")),
	)
}
