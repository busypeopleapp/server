package projectgroups

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchID changes a project group. Only its admins and the workspace
// admins may change it.
func (r *Resources) HandlePatchID(ctx context.Context, in PatchIDInput) (route.Response, error) {
	caller := actor(in.Workspace, in.User.ID())
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, caller); restErr != nil {
		return route.Response{}, restErr
	}
	err := r.projects.UpdateGroup(ctx, in.ID, module.UpdateGroupParams{
		Name:        in.Name,
		Slug:        in.Slug,
		Description: in.Description,
		LucideIcon:  in.LucideIcon,
		Private:     in.Private,
		Actor:       new(in.User.ID()),
	})
	if err != nil {
		return route.Response{}, r.groupError(ctx, err)
	}
	g, restErr := r.loadGroup(ctx, in.ID, in.WorkspaceID, caller)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return route.Response{StatusCode: http.StatusOK, Response: NewProjectGroupOutput(g)}, nil
}

// RegisterPatchIDRoute registers PATCH /project-groups/{id}.
func (r *Resources) RegisterPatchIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodPatch, "/{id}",
		r.HandlePatchID,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ProjectGroupOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Updated project group")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Caller is neither a group admin nor a workspace admin")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A project group with this name or slug already exists in the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update project group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN, "Change some properties of a project group")),
	)
}
