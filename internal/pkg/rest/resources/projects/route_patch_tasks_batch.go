package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandlePatchTasksBatch applies one partial-update payload to a set
// of tasks in the same project, atomically. Project member /
// workspace admin gate.
//
// Atomicity: the SQL UPDATE filters by `project = $1`, so any input
// task id that doesn't belong to the project gets silently dropped.
// The domain detects the count mismatch, rolls back the transaction
// via [module.TasksNotFoundError], and the handler renders that as a
// 404 listing the missing ids. No partial application — either every
// id was valid and the batch committed, or nothing changed.
//
// `completed` / `archived` here use a generic `update` activity row
// per task, not the lifecycle-specific `complete` / `archive`
// activity the dedicated PUT routes emit. Consumers that care about
// state transitions should listen on the PUT routes for one-task
// flows or diff `completed_at` / `archived_at` snapshots themselves.
func (r *Resources) HandlePatchTasksBatch(ctx context.Context, in PatchTasksBatchInput) (route.Response, error) {
	loc := locale.Get(ctx)

	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, in.User.ID()); restErr != nil {
		return route.Response{}, restErr
	}

	actor := in.User.ID()
	params := module.BulkUpdateTasksParams{
		Project:   in.ID,
		TaskIDs:   in.TaskIDs,
		Assignee:  in.Assignee,
		DueDate:   in.DueDate,
		Milestone: in.Milestone,
		Sprint:    in.Sprint,
		Completed: in.Completed,
		Archived:  in.Archived,
		Actor:     &actor,
	}

	tasks, err := r.projects.BulkUpdateTasks(ctx, params)
	switch {
	case errors.Is(err, module.ErrNoTaskUpdates):
		return route.Response{}, resterrors.NewInvalidRequest(
			loc.Get("at least one of assignee, due_date, milestone, sprint, completed or archived must be set"),
		)
	case planningError(ctx, err) != nil:
		return route.Response{}, planningError(ctx, err)
	case err != nil:
		if notFound, ok := errors.AsType[module.TasksNotFoundError](err); ok {
			return route.Response{}, resterrors.NewNotFound(
				fmt.Sprintf("%s: %s",
					loc.Get("some tasks do not exist in this project"),
					formatMissingIDs(notFound.Missing),
				),
			)
		}
		return route.Response{}, fmt.Errorf("failed to bulk update tasks: %w", err)
	}

	list, errOut := r.taskOutputs(ctx, p, tasks...)
	if errOut != nil {
		return route.Response{}, errOut
	}
	return route.Response{
		StatusCode: http.StatusOK,
		Response:   TasksOutput{List: list},
	}, nil
}

// formatMissingIDs renders the slice as a comma-separated string for
// the 404 response detail. Bounded above by the route validator
// (max=50) so the message stays human-readable.
func formatMissingIDs(ids []types.IDV7) string {
	strs := make([]string, len(ids))
	for i, id := range ids {
		strs[i] = id.String()
	}
	return strings.Join(strs, ", ")
}

// RegisterPatchTasksBatchRoute registers PATCH /{id}/tasks_batch.
func (r *Resources) RegisterPatchTasksBatchRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{id}/tasks_batch", r.HandlePatchTasksBatch,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &TasksOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "The updated tasks")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "One or more task ids do not belong to the project")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Task id list is empty / exceeds 50, or no mutable field was set")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Bulk PATCH a list of tasks")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Apply a single partial-update payload (assignee / due_date / completed / archived) to every task in the id list. Atomic: any id outside the path-scoped project rolls back the whole batch.",
		)),
		route.WithScope("tasks:write"),
	)
}
