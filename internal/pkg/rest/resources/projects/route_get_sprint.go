package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetSprint returns one sprint of the project: a number, or
// "current". Any workspace member can, unless the project is private; 404
// while sprints are disabled.
func (r *Resources) HandleGetSprint(ctx context.Context, in GetSprintInput) (route.Response, error) {
	loc := locale.Get(ctx)
	notFound := resterrors.NewNotFound(loc.Get("sprint does not exist"))

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, new(in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	settings := p.Sprints()
	if !settings.Enabled {
		return route.Response{}, notFound
	}
	number := settings.Current
	if in.Sprint != currentSprint {
		n, err := strconv.ParseInt(in.Sprint, 10, 32)
		if err != nil || n < 1 {
			return route.Response{}, notFound
		}
		number = int32(n)
	}
	sprint, err := r.projects.GetSprint(ctx, in.ID, number)
	if errors.Is(err, module.ErrSprintsDisabled) || errors.Is(err, module.ErrInvalidSprint) {
		return route.Response{}, notFound
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get sprint: %w", err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: getSprintOutput(sprint)}, nil
}

// RegisterGetSprintRoute registers GET /{id}/sprints/{sprint}.
func (r *Resources) RegisterGetSprintRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/sprints/{sprint}", r.HandleGetSprint,
		route.WithResponse(http.StatusOK, &SprintOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The sprint")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Sprints are disabled, or the sprint number is invalid")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a sprint")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Get a sprint of the project by number, or the current one with current")),
		route.WithScope("tasks:read"),
	)
}
