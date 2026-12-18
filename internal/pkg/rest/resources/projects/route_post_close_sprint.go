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
)

//go:generate bptool inputs -in $GOFILE

// HandlePostCloseSprint closes the current sprint: its open tasks move
// to the next sprint, which becomes current. Project / workspace admins
// only; 409 while sprints are disabled. Returns the new current sprint.
func (r *Resources) HandlePostCloseSprint(ctx context.Context, in PostCloseSprintInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}

	actor := in.User.ID()
	next, err := r.projects.CloseSprint(ctx, in.ID, &actor)
	switch {
	case errors.Is(err, module.ErrSprintsDisabled):
		return route.Response{}, resterrors.NewConflict(loc.Get("sprints are disabled for this project"))
	case errors.Is(err, module.ErrSprintAlreadyClosed):
		return route.Response{}, resterrors.NewConflict(loc.Get("the sprint was closed meanwhile"))
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to close sprint: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getSprintOutput(next)}, nil
}

// RegisterPostCloseSprintRoute registers POST /{id}/sprints/current/close.
func (r *Resources) RegisterPostCloseSprintRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/sprints/current/close", r.HandlePostCloseSprint,
		route.WithResponse(http.StatusOK, &SprintOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The new current sprint")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Sprints are disabled for this project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Close the current sprint")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Closes the current sprint: its open tasks move to the next sprint, which becomes current. Completed and archived tasks stay in the closed sprint.",
		)),
	)
}
