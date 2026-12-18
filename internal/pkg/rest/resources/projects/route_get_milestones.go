package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetMilestones lists the milestones of a project: open ones
// first, then by due date, then by name. Any workspace member can,
// unless the project is private. Empty while the project has milestones
// disabled.
func (r *Resources) HandleGetMilestones(ctx context.Context, in GetMilestonesInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	list := []MilestoneOutput{}
	if p.MilestonesEnabled() {
		milestones, err := r.projects.ListMilestones(ctx, in.ID)
		if err != nil {
			return route.Response{}, fmt.Errorf("failed to list milestones: %w", err)
		}
		list = slicesteroid.Map(milestones, getMilestoneOutput)
	}
	return route.Response{StatusCode: http.StatusOK, Response: MilestonesOutput{List: list}}, nil
}

// RegisterGetMilestonesRoute registers GET /{id}/milestones.
func (r *Resources) RegisterGetMilestonesRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/milestones", r.HandleGetMilestones,
		route.WithResponse(http.StatusOK, &MilestonesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Milestones of the project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project milestones")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Returns the milestones of the project, open ones first, then by due date and name. Empty while the project has milestones disabled",
		)),
		route.WithScope("tasks:read"),
	)
}

// loadMilestoneInProject loads a milestone of the project. Returns 404
// for a milestone of another project, and while the project has
// milestones disabled (they are hidden then).
func (r *Resources) loadMilestoneInProject(
	ctx context.Context,
	p module.Project,
	milestoneID types.IDV7,
) (module.Milestone, *resterrors.Error) {
	loc := locale.Get(ctx)
	notFound := resterrors.NewNotFound(loc.Get("milestone does not exist in this project"))
	if !p.MilestonesEnabled() {
		return module.Milestone{}, notFound
	}
	m, err := r.projects.GetMilestone(ctx, milestoneID)
	if errors.Is(err, module.ErrNoSuchMilestone) || (err == nil && m.Project != p.ID()) {
		return module.Milestone{}, notFound
	}
	if err != nil {
		return module.Milestone{}, resterrors.NewServer()
	}
	return m, nil
}

// milestoneWriteError maps the errors of a milestone create, update,
// completion or delete to REST errors; nil for any other error.
func milestoneWriteError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrInvalidMilestoneName):
		return resterrors.NewInvalidRequest(loc.Get("invalid milestone name"))
	case errors.Is(err, module.ErrUsedMilestoneName):
		return resterrors.NewConflict(loc.Get("milestone name already used in this project"))
	}
	return milestoneLinkError(ctx, err)
}

// milestoneLinkError maps the errors of setting a milestone (on a task,
// or writing milestones) to REST errors; nil for any other error.
func milestoneLinkError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, module.ErrMilestonesDisabled):
		return resterrors.NewConflict(loc.Get("milestones are disabled for this project"))
	case errors.Is(err, module.ErrNoSuchMilestone):
		return resterrors.NewNotFound(loc.Get("milestone does not exist in this project"))
	case errors.Is(err, module.ErrMilestoneOnSubTask):
		return resterrors.NewInvalidRequest(loc.Get("sub-tasks cannot belong to a milestone"))
	}
	return nil
}
