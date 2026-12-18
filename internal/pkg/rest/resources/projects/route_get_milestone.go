package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMilestone returns one milestone of the project. Any workspace
// member can, unless the project is private; 404 while milestones are
// disabled.
func (r *Resources) HandleGetMilestone(ctx context.Context, in GetMilestoneInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	m, restErr := r.loadMilestoneInProject(ctx, p, in.MilestoneID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return route.Response{StatusCode: http.StatusOK, Response: getMilestoneOutput(m)}, nil
}

// RegisterGetMilestoneRoute registers GET /{id}/milestones/{milestone_id}.
func (r *Resources) RegisterGetMilestoneRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/milestones/{milestone_id}", r.HandleGetMilestone,
		route.WithResponse(http.StatusOK, &MilestoneOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The milestone")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Milestone does not exist in this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a milestone")),
		route.WithScope("tasks:read"),
	)
}
