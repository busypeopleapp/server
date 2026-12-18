package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchTask partially updates a task. Project member / workspace
// admin gate.
func (r *Resources) HandlePatchTask(ctx context.Context, in PatchTaskInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}
	if _, restErr = r.loadTaskInProject(ctx, in.TaskID, in.ID, in.WorkspaceID); restErr != nil {
		return route.Response{}, restErr
	}

	actor := in.User.ID()
	params := module.UpdateTaskParams{
		Name:      in.Name,
		Assignee:  in.Assignee,
		Status:    in.Status,
		DueDate:   in.DueDate,
		Milestone: in.Milestone,
		Sprint:    in.Sprint,
		Actor:     &actor,
	}
	if in.Labels != nil {
		values, err := labelsrest.Values(*in.Labels, r.categoriesOf(ctx, in.ID))
		if err != nil {
			return route.Response{}, labelsrest.Error(ctx, err)
		}
		params.Labels = &values
	}

	t, err := r.projects.UpdateTask(ctx, in.TaskID, params)
	switch {
	case errors.Is(err, module.ErrInvalidTaskName):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("invalid task name"))
	case errors.Is(err, module.ErrNoSuchTask):
		return route.Response{}, resterrors.NewNotFound(loc.Get("task does not exist"))
	case errors.Is(err, module.ErrNoSuchTaskStatus):
		return route.Response{}, resterrors.NewNotFound(loc.Get("status does not exist in this project"))
	case planningError(ctx, err) != nil:
		return route.Response{}, planningError(ctx, err)
	case labelsrest.RESTError(ctx, err) != nil:
		return route.Response{}, labelsrest.RESTError(ctx, err)
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to update task: %w", err)
	}
	out, errOut := r.taskFamilyOutput(ctx, p, t)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterPatchTaskRoute registers PATCH /{id}/tasks/{task_id}.
func (r *Resources) RegisterPatchTaskRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/tasks/{task_id}", r.HandlePatchTask,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The updated task")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Update a task")),
		route.WithScope("tasks:write"),
	)
}
