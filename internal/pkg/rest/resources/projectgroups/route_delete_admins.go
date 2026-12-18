package projectgroups

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteAdmin revokes the admin flag of a group member, who stays a
// member. Idempotent. Only the group admins and the workspace admins may do
// it.
func (r *Resources) HandleDeleteAdmin(ctx context.Context, in MemberInput) (http.Header, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.UnsetGroupAdmin(ctx, in.ID, in.UserID); err != nil {
		return nil, r.groupError(ctx, err)
	}
	return nil, nil
}

// RegisterDeleteAdminRoute registers DELETE /project-groups/{id}/admins/{user_id}.
func (r *Resources) RegisterDeleteAdminRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/{id}/admins/{user_id}",
		r.HandleDeleteAdmin,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Admin revoked")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a group admin nor a workspace admin")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Revoke project group admin")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Revoke the admin flag of a project group member, who stays a member.")),
	)
}
