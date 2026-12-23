package projectgroups

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTaskStatuses lists the task statuses of a project group, which
// its projects inheriting them use. Whoever may read the group's labels
// may read them.
func (r *Resources) HandleGetTaskStatuses(ctx context.Context, in GetTaskStatusesInput) (route.Response, error) {
	if _, err := r.projects.GroupLabelsReadable(
		ctx,
		in.WorkspaceID,
		in.ID,
		actor(in.Workspace, in.User.ID()),
	); err != nil {
		return route.Response{}, r.groupError(ctx, err)
	}
	statuses, err := r.projects.ListGroupTaskStatuses(ctx, in.ID)
	if err != nil {
		return route.Response{}, statusError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: statusesrest.TaskStatuses(statuses)}, nil
}

// HandlePostTaskStatus creates a task status of a project group. Group /
// workspace admins only.
func (r *Resources) HandlePostTaskStatus(ctx context.Context, in PostTaskStatusInput) (route.Response, error) {
	if restErr := r.requireManagedGroup(ctx, in.ID, in.WorkspaceID, actor(in.Workspace, in.User.ID())); restErr != nil {
		return route.Response{}, restErr
	}
	s, err := r.projects.CreateTaskStatus(ctx, module.CreateTaskStatusParams{
		Group:         new(in.ID),
		Name:          in.Name,
		Color:         in.Color,
		FromTodo:      in.FromTodo,
		AfterStatuses: in.AfterStatuses,
		VisualEditorX: in.VisualEditorX,
		VisualEditorY: in.VisualEditorY,
		Completes:     in.Completes,
	})
	if err != nil {
		return route.Response{}, statusError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: statusesrest.TaskStatus(s)}, nil
}

// HandlePatchTaskStatus partially updates a task status of a project
// group. Group / workspace admins only.
func (r *Resources) HandlePatchTaskStatus(ctx context.Context, in PatchTaskStatusInput) (route.Response, error) {
	if restErr := r.requireGroupStatus(
		ctx,
		in.ID,
		in.WorkspaceID,
		in.StatusID,
		actor(in.Workspace, in.User.ID()),
	); restErr != nil {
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
		return route.Response{}, statusError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: statusesrest.TaskStatus(s)}, nil
}

// HandleDeleteTaskStatus deletes a task status of a project group:
// refused (409) while a task of a project inheriting it uses it, or
// another status of the group comes after it. Group / workspace admins
// only.
func (r *Resources) HandleDeleteTaskStatus(ctx context.Context, in TaskStatusInput) (http.Header, error) {
	if restErr := r.requireGroupStatus(
		ctx,
		in.ID,
		in.WorkspaceID,
		in.StatusID,
		actor(in.Workspace, in.User.ID()),
	); restErr != nil {
		return nil, restErr
	}
	if err := r.projects.DeleteTaskStatus(ctx, in.StatusID); err != nil {
		return nil, statusError(ctx, err)
	}
	return nil, nil
}

// RegisterTaskStatusesRoutes registers the routes of a project group's
// task statuses.
func (r *Resources) RegisterTaskStatusesRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/task-statuses", r.HandleGetTaskStatuses,
		route.WithResponse(http.StatusOK, &statusesrest.TaskStatusesOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task statuses of the project group, in their order")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project group does not exist in this workspace")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List project group task statuses")),
		route.WithScope("tasks:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/task-statuses", r.HandlePostTaskStatus,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &statusesrest.TaskStatusOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The created task status")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A status with the same name already exists in the group")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a project group task status")),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/task-statuses/{status_id}", r.HandlePatchTaskStatus,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &statusesrest.TaskStatusOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated task status")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task status does not exist in this group")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a project group task status")),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/task-statuses/{status_id}",
		r.HandleDeleteTaskStatus,
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a project group task status")),
	)
}

// requireGroupStatus checks the caller manages the group and the status
// is the group's.
func (r *Resources) requireGroupStatus(
	ctx context.Context,
	group, workspace, status types.IDV7,
	caller module.Actor,
) *resterrors.Error {
	if restErr := r.requireManagedGroup(ctx, group, workspace, caller); restErr != nil {
		return restErr
	}
	if _, err := r.projects.GroupTaskStatus(ctx, group, status); err != nil {
		restErr, _ := errors.AsType[*resterrors.Error](statusError(ctx, err))
		if restErr == nil {
			restErr = resterrors.NewServer()
		}
		return restErr
	}
	return nil
}

// statusError is the REST error of a task status change of a group (see
// [statusesrest.Error]).
func statusError(ctx context.Context, err error) error {
	return statusesrest.Error(ctx, err)
}
