package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchTaskStatus partially updates a task status. Project /
// workspace admin gate.
func (r *Resources) HandlePatchTaskStatus(ctx context.Context, in PatchTaskStatusInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireStatusInProject(ctx, in.StatusID, in.ID); restErr != nil {
		return route.Response{}, restErr
	}

	s, err := r.projects.UpdateTaskStatus(ctx, in.StatusID, module.UpdateTaskStatusParams{
		Name:          in.Name,
		Color:         in.Color,
		FromTodo:      in.FromTodo,
		AfterStatuses: in.AfterStatuses,
		VisualEditorX: in.VisualEditorX,
		VisualEditorY: in.VisualEditorY,
		Completes:     in.Completes,
	})
	if err != nil {
		return route.Response{}, statusError(ctx, err, "failed to update task status")
	}
	return route.Response{StatusCode: http.StatusOK, Response: statusesrest.TaskStatus(s)}, nil
}

// RegisterPatchTaskStatusRoute registers PATCH /{id}/task-statuses/{status_id}.
func (r *Resources) RegisterPatchTaskStatusRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/task-statuses/{status_id}", r.HandlePatchTaskStatus,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &statusesrest.TaskStatusOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated task status")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task status does not exist")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "TaskStatusManagedByGroup: a status of the project's group")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a task status")),
	)
}
