package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleDeleteMilestone deletes a milestone: its tasks and boards lose
// it and its description document is deleted. Project / workspace
// admins only; 404 while milestones are disabled. Registered via
// [rest.AddNoOutputRoute]: the success response is `204 No Content`.
func (r *Resources) HandleDeleteMilestone(ctx context.Context, in DeleteMilestoneInput) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}
	if _, restErr = r.loadMilestoneInProject(ctx, p, in.MilestoneID); restErr != nil {
		return nil, restErr
	}

	actor := in.User.ID()
	err := r.projects.DeleteMilestone(ctx, in.MilestoneID, &actor)
	if restErr = milestoneWriteError(ctx, err); restErr != nil {
		return nil, restErr
	}
	if err != nil {
		return nil, fmt.Errorf("failed to delete milestone: %w", err)
	}
	return nil, nil
}

// RegisterDeleteMilestoneRoute registers DELETE /{id}/milestones/{milestone_id}.
func (r *Resources) RegisterDeleteMilestoneRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/milestones/{milestone_id}", r.HandleDeleteMilestone,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a milestone")),
	)
}
