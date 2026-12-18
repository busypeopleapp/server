package projects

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

// HandlePutMilestoneCompleted marks a milestone completed or reopens
// it. Project / workspace admins only; 404 while milestones are
// disabled.
func (r *Resources) HandlePutMilestoneCompleted(
	ctx context.Context,
	in PutMilestoneCompletedInput,
) (route.Response, error) {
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
	m, err := r.projects.SetMilestoneCompleted(ctx, in.MilestoneID, in.Completed, &actor)
	if restErr = milestoneWriteError(ctx, err); restErr != nil {
		return route.Response{}, restErr
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to set milestone completion: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getMilestoneOutput(m)}, nil
}

// RegisterPutMilestoneCompletedRoute registers PUT /{id}/milestones/{milestone_id}/completed.
func (r *Resources) RegisterPutMilestoneCompletedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/milestones/{milestone_id}/completed",
		r.HandlePutMilestoneCompleted,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &MilestoneOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated milestone")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Milestone does not exist in this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Toggle milestone completion")),
	)
}
