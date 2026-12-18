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

// HandleGetBySlug reads a project group of the session workspace by its
// slug, as HandleGetByID.
func (r *Resources) HandleGetBySlug(ctx context.Context, in GetBySlugInput) (route.Response, error) {
	caller := actor(in.Workspace, in.User.ID())
	g, err := r.projects.GetGroupBySlug(ctx, in.WorkspaceID, in.Slug, caller)
	if err != nil {
		return route.Response{}, r.groupError(ctx, err)
	}
	out, err := r.groupWithProjects(ctx, g, caller, in.Archived)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the projects of the group: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetBySlugRoute registers GET /project-groups/by_slug/{slug}.
func (r *Resources) RegisterGetBySlugRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/by_slug/{slug}",
		r.HandleGetBySlug,
		route.WithResponse(http.StatusOK, &ProjectGroupWithProjectsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group with its projects")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No project group has this slug in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get project group by slug")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Read a project group of the session workspace by its slug, with the projects of it the caller sees")),
		route.WithScope("tasks:read"),
	)
}
