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

// HandleDeleteID deletes a project group; its projects stay, out of any
// group. Only its admins and the workspace admins may delete it.
func (r *Resources) HandleDeleteID(ctx context.Context, in IDInput) (http.Header, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.DeleteGroup(ctx, in.ID, new(in.User.ID())); err != nil {
		return nil, r.groupError(ctx, err)
	}
	return nil, nil
}

// RegisterDeleteIDRoute registers DELETE /project-groups/{id}.
func (r *Resources) RegisterDeleteIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/{id}",
		r.HandleDeleteID,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group deleted")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a group admin nor a workspace admin")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete project group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Delete a project group; its projects stay, out of any group")),
	)
}
