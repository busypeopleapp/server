package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutTaskCompleted toggles a task's completion state, and completes
// its open sub-tasks too with `with_sub_tasks`. Project member / workspace
// admin gate (anyone can mark a task done).
func (r *Resources) HandlePutTaskCompleted(ctx context.Context, in PutTaskCompletedInput) (route.Response, error) {
	return r.runTaskFlagToggle(ctx,
		in.WorkspaceID, in.ID, in.TaskID, in.Workspace, in.User.ID(),
		"failed to toggle task completion",
		func(actor types.IDV7) (module.Task, error) {
			if in.Completed && in.WithSubTasks {
				return r.projects.CompleteTaskWithSubTasks(ctx, in.TaskID, &actor)
			}
			return r.projects.SetTaskCompleted(ctx, in.TaskID, in.Completed, &actor)
		})
}

// RegisterPutTaskCompletedRoute registers PUT /{id}/tasks/{task_id}/completed.
func (r *Resources) RegisterPutTaskCompletedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/tasks/{task_id}/completed", r.HandlePutTaskCompleted,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated task")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Toggle task completion")),
		route.WithScope("tasks:write"),
	)
}
