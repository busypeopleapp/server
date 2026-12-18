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

// HandlePutTaskArchived toggles a task's archived state. Project
// member / workspace admin gate.
func (r *Resources) HandlePutTaskArchived(ctx context.Context, in PutTaskArchivedInput) (route.Response, error) {
	return r.runTaskFlagToggle(ctx,
		in.WorkspaceID, in.ID, in.TaskID, in.Workspace, in.User.ID(),
		"failed to toggle task archive state",
		func(actor types.IDV7) (module.Task, error) {
			return r.projects.SetTaskArchived(ctx, in.TaskID, in.Archived, &actor)
		})
}

// RegisterPutTaskArchivedRoute registers PUT /{id}/tasks/{task_id}/archived.
func (r *Resources) RegisterPutTaskArchivedRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/tasks/{task_id}/archived", r.HandlePutTaskArchived,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated task")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Toggle task archive state")),
		route.WithScope("tasks:write"),
	)
}
