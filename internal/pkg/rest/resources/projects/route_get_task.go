package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTask retrieves a single task by id within a project.
func (r *Resources) HandleGetTask(ctx context.Context, in GetTaskInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}
	t, restErr := r.loadTaskInProject(ctx, in.TaskID, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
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

// RegisterGetTaskRoute registers GET /{id}/tasks/{task_id}.
func (r *Resources) RegisterGetTaskRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/tasks/{task_id}", r.HandleGetTask,
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task information")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task does not exist")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Get task by id")),
		route.WithScope("tasks:read"),
	)
}

// maxTodoPages is the most pages todo_pages lists.
const maxTodoPages = 20

// todoPages returns the pages the caller can see with a to-do linked to
// task id, sorted by name; none for no caller.
func (r *Resources) todoPages(
	ctx context.Context,
	ws wsPkg.Workspace,
	workspaceID, id types.IDV7,
) ([]TodoPageOutput, error) {
	user := authctx.GetUserID(ctx)
	if user == nil {
		return nil, nil
	}
	admin, err := ws.IsAdmin(ctx, *user)
	if err != nil {
		return nil, fmt.Errorf("failed to check workspace admin: %w", err)
	}
	pages, _, err := r.documents.List(ctx, docsModule.ListParams{
		Workspace: workspaceID,
		TodoTask:  &id,
		Viewer:    &docsModule.Viewer{User: *user, Admin: admin},
		Limit:     maxTodoPages,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list the pages of a task's to-dos: %w", err)
	}
	if len(pages) == 0 {
		return nil, nil
	}
	out := make([]TodoPageOutput, 0, len(pages))
	for _, p := range pages {
		out = append(out, TodoPageOutput{ID: p.ID, Name: p.Name})
	}
	return out, nil
}
