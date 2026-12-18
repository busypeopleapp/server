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

// HandlePutTaskClosed closes a task, done without being completed, or
// reopens a closed one, and closes its open sub-tasks too with
// `with_sub_tasks`. Project member / workspace admin gate, as for
// completion: closing is allowed whatever the task's status.
func (r *Resources) HandlePutTaskClosed(ctx context.Context, in PutTaskClosedInput) (route.Response, error) {
	return r.runTaskFlagToggle(ctx,
		in.WorkspaceID, in.ID, in.TaskID, in.Workspace, in.User.ID(),
		"failed to toggle task closing",
		func(actor types.IDV7) (module.Task, error) {
			if in.Closed && in.WithSubTasks {
				return r.projects.CloseTaskWithSubTasks(ctx, in.TaskID, &actor)
			}
			return r.projects.SetTaskClosed(ctx, in.TaskID, in.Closed, &actor)
		})
}

// RegisterPutTaskClosedRoute registers PUT /{id}/tasks/{task_id}/closed.
func (r *Resources) RegisterPutTaskClosedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/tasks/{task_id}/closed", r.HandlePutTaskClosed,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated task")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Close or reopen a task")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Closes a task, done without being completed (whatever its status; a completed task becomes closed), or reopens a closed one, keeping its status. Reopening a task that is not closed changes nothing.",
		)),
		route.WithScope("tasks:write"),
	)
}
