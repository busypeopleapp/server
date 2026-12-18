package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandlePutTaskPosition moves a task in the manual order, into another
// status column when `status` is set, and under another task (or out of
// its parent) when `parent_task` is set. Project member /
// workspace admin gate. See [module.Instance.MoveTask] for the ordering
// rules.
func (r *Resources) HandlePutTaskPosition(ctx context.Context, in PutTaskPositionInput) (route.Response, error) {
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
	params := module.MoveTaskParams{
		Task:   in.TaskID,
		Parent: in.ParentTask,
		Status: in.Status,
		Reopen: in.Reopen,
		Actor:  &actor,
	}
	if in.After.Valid {
		params.After = &in.After.IDV7
	}

	t, err := r.projects.MoveTask(ctx, params)
	switch {
	case errors.Is(err, module.ErrNoSuchTask):
		return route.Response{}, resterrors.NewNotFound(loc.Get("task does not exist"))
	case errors.Is(err, module.ErrNoSuchTaskStatus):
		return route.Response{}, resterrors.NewNotFound(loc.Get("status does not exist in this project"))
	case errors.Is(err, module.ErrSubTaskNesting):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("sub-tasks may not have sub-tasks"))
	case errors.Is(err, module.ErrTaskHasSubTasks):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("a task with sub-tasks cannot become a sub-task"))
	case errors.Is(err, module.ErrTaskOwnParent):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("a task cannot be its own parent"))
	case errors.Is(err, module.ErrParentArchived):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("the parent task is archived"))
	case errors.Is(err, module.ErrInvalidTaskAnchor):
		return route.Response{}, resterrors.NewInvalidRequest(
			loc.Get("the after task must be in the column or parent the task is moved to"),
		)
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to move task: %w", err)
	}
	out, errOut := r.taskFamilyOutput(ctx, p, t)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// RegisterPutTaskPositionRoute registers PUT /{id}/tasks/{task_id}/position.
func (r *Resources) RegisterPutTaskPositionRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPut, "/{id}/tasks/{task_id}/position", r.HandlePutTaskPosition,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The moved task")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Project, task, parent task or status does not exist")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"The after task is not in the target group, or the parent task is the task itself, a sub-task or archived, or the task has sub-tasks and is moved under a parent",
			)),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Move a task in the manual order")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Places the task right after another task of the target group, or first, and optionally moves it to another status column, or under another task (or out of its parent) with parent_task. A task moved under a parent leaves its milestone and sprint, and keeps its status unless status is set. Other tasks shift to keep the order contiguous. A new parent records an update activity detailed parent, and the old and new parents get a task.updated event.",
		)),
		route.WithScope("tasks:write"),
	)
}
