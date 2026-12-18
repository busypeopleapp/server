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

// HandleDeleteTask drops a task (cascades sub-tasks). Project /
// workspace admin gate — task deletion is destructive enough to
// require the same role as project lifecycle ops.
//
// Registered via [rest.AddNoOutputRoute] — the response is `204 No
// Content` with no body, so the handler returns `(http.Header, error)`.
func (r *Resources) HandleDeleteTask(ctx context.Context, in DeleteTaskInput) (http.Header, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return nil, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return nil, restErr
	}
	if _, restErr = r.loadTaskInProject(ctx, in.TaskID, in.ID, in.WorkspaceID); restErr != nil {
		return nil, restErr
	}

	actor := in.User.ID()
	if err := r.projects.DeleteTask(ctx, in.TaskID, &actor); err != nil {
		return nil, fmt.Errorf("failed to delete task: %w", err)
	}
	return nil, nil
}

// RegisterDeleteTaskRoute registers DELETE /{id}/tasks/{task_id}.
func (r *Resources) RegisterDeleteTaskRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/tasks/{task_id}", r.HandleDeleteTask,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a task (cascades sub-tasks)")),
	)
}
