package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/db"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostMilestone creates a milestone. Project / workspace admins
// only; 409 while the project has milestones disabled.
func (r *Resources) HandlePostMilestone(ctx context.Context, in PostMilestoneInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}

	actor := in.User.ID()
	params := module.CreateMilestoneParams{
		Project: in.ID,
		Name:    in.Name,
		DueDate: in.DueDate,
		Actor:   &actor,
	}
	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	description, err := r.createDescription(
		ctx,
		in.WorkspaceID,
		in.ID,
		docsModule.ProfileMilestoneDescription,
		in.Description,
		in.DescriptionMarkdown,
		actor,
		tx[0],
	)
	if err != nil {
		return route.Response{}, err
	}
	params.DescriptionDocument = &description

	m, err := r.projects.CreateMilestone(ctx, params, tx...)
	if restErr = milestoneWriteError(ctx, err); restErr != nil {
		return route.Response{}, restErr
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to create milestone: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getMilestoneOutput(m)}, nil
}

// RegisterPostMilestoneRoute registers POST /{id}/milestones.
func (r *Resources) RegisterPostMilestoneRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/milestones", r.HandlePostMilestone,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &MilestoneOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created milestone")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Milestones are disabled, or the name is already used")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a milestone")),
	)
}
