package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTaskByNumber retrieves a task of the session workspace by its
// number. The task's project must be visible to the caller, as for
// [Resources.HandleGetTask]; otherwise the task is reported as not found.
func (r *Resources) HandleGetTaskByNumber(ctx context.Context, in GetTaskByNumberInput) (route.Response, error) {
	loc := locale.Get(ctx)
	notFound := resterrors.NewNotFound(loc.Get("task does not exist"))

	t, err := r.projects.GetTaskByNumber(ctx, in.WorkspaceID, in.Number)
	if errors.Is(err, module.ErrNoSuchTask) {
		return route.Response{}, notFound
	}
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to get task by number: %w", err)
	}
	p, restErr := r.loadProjectInWorkspace(ctx, t.Project, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, notFound
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, notFound
	}
	out, errOut := r.taskFamilyOutput(ctx, p, t)
	if errOut != nil {
		return route.Response{}, errOut
	}
	if out.TodoPages, errOut = r.todoPages(ctx, in.Workspace, in.WorkspaceID, t.ID); errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterGetTaskByNumberRoute registers GET /tasks/by_number/{number}.
func (r *Resources) RegisterGetTaskByNumberRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/tasks/by_number/{number}", r.HandleGetTaskByNumber,
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The task, with its project")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No visible task has this number in the workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get a task by number")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Get a task of the session workspace by its number (the #123 shown to people)")),
		route.WithScope("tasks:read"),
	)
}
