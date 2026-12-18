package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchMilestone partially updates a milestone. Project /
// workspace admins only; 404 while milestones are disabled.
func (r *Resources) HandlePatchMilestone(ctx context.Context, in PatchMilestoneInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	if _, restErr = r.loadMilestoneInProject(ctx, p, in.MilestoneID); restErr != nil {
		return route.Response{}, restErr
	}

	actor := in.User.ID()
	params := module.UpdateMilestoneParams{
		Name:    in.Name,
		DueDate: in.DueDate,
		Actor:   &actor,
	}
	m, err := r.projects.UpdateMilestone(ctx, in.MilestoneID, params)
	if restErr = milestoneWriteError(ctx, err); restErr != nil {
		return route.Response{}, restErr
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to update milestone: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getMilestoneOutput(m)}, nil
}

// RegisterPatchMilestoneRoute registers PATCH /{id}/milestones/{milestone_id}.
func (r *Resources) RegisterPatchMilestoneRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/milestones/{milestone_id}", r.HandlePatchMilestone,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &MilestoneOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated milestone")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Milestone does not exist in this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a milestone")),
	)
}
