package projectgroups

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetByID reads a project group with the projects of it the caller
// sees.
func (r *Resources) HandleGetByID(ctx context.Context, in GetByIDInput) (route.Response, error) {
	caller := actor(in.Workspace, in.User.ID())
	g, restErr := r.loadGroup(ctx, in.ID, in.WorkspaceID, caller)
	if restErr != nil {
		return route.Response{}, restErr
	}
	out, err := r.groupWithProjects(ctx, g, caller, in.Archived)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the projects of the group: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetByIDRoute registers GET /project-groups/{id}.
func (r *Resources) RegisterGetByIDRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/{id}",
		r.HandleGetByID,
		route.WithResponse(http.StatusOK, &ProjectGroupWithProjectsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group with its projects")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get project group")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Read a project group with the projects of it the caller sees")),
		route.WithScope("tasks:read"),
	)
}
