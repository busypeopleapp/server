package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/db"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePostTask creates a new task. Project member / workspace admin gate.
func (r *Resources) HandlePostTask(ctx context.Context, in PostTaskInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}

	actor := in.User.ID()
	params := createTaskParams(in, actor)
	if len(in.Labels) > 0 {
		values, errLabels := labelsrest.Values(in.Labels, r.categoriesOf(ctx, in.ID))
		if errLabels != nil {
			return route.Response{}, labelsrest.Error(ctx, errLabels)
		}
		params.Labels = values
	}

	ownTx, tx, err := db.EnsureTx(ctx, r.db, nil)
	if err != nil {
		return route.Response{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, r.logger)

	description, err := r.createDescription(
		ctx,
		in.WorkspaceID,
		in.ID,
		docsModule.ProfileTaskDescription,
		in.Description,
		in.DescriptionMarkdown,
		actor,
		tx[0],
	)
	if err != nil {
		return route.Response{}, err
	}
	params.DescriptionDocument = &description

	t, err := r.projects.CreateTask(ctx, params, tx...)
	switch {
	case errors.Is(err, module.ErrInvalidTaskName):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("invalid task name"))
	case errors.Is(err, module.ErrNoSuchTask):
		return route.Response{}, resterrors.NewNotFound(loc.Get("parent task does not exist"))
	case errors.Is(err, module.ErrSubTaskNesting):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("sub-tasks may not have sub-tasks"))
	case errors.Is(err, module.ErrParentTaskMismatch):
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("parent task does not belong to this project"))
	case errors.Is(err, module.ErrNoSuchTaskStatus):
		return route.Response{}, resterrors.NewNotFound(loc.Get("status does not exist in this project"))
	case planningError(ctx, err) != nil:
		return route.Response{}, planningError(ctx, err)
	case labelsrest.RESTError(ctx, err) != nil:
		return route.Response{}, labelsrest.RESTError(ctx, err)
	case err != nil:
		return route.Response{}, fmt.Errorf("failed to create task: %w", err)
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return route.Response{}, err
	}
	out, errOut := r.taskFamilyOutput(ctx, p, t)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// RegisterPostTaskRoute registers POST /{id}/tasks.
func (r *Resources) RegisterPostTaskRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/tasks", r.HandlePostTask,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &TaskOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The newly-created task")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Create a task")),
		route.WithScope("tasks:write"),
	)
}

// createTaskParams builds the task creation parameters from the input.
func createTaskParams(in PostTaskInput, actor types.IDV7) module.CreateTaskParams {
	params := module.CreateTaskParams{
		Project: in.ID,
		Name:    in.Name,
		Actor:   &actor,
	}
	if in.ParentTask.Valid {
		id := in.ParentTask.IDV7
		params.ParentTask = &id
	}
	if in.Assignee.Valid {
		id := in.Assignee.IDV7
		params.Assignee = &id
	}
	if in.Status.Valid {
		id := in.Status.IDV7
		params.Status = &id
	}
	if in.DueDate != nil {
		params.DueDate = in.DueDate
	}
	if in.Milestone.Valid {
		params.Milestone = &in.Milestone.IDV7
	}
	params.Sprint = in.Sprint
	return params
}
