package projects

import (
	"context"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTasks lists tasks of a project with optional filters
// (parent_task / top_level_only / name / assignee / status / milestone /
// sprint / tag / with_due / due_after / due_before / archived /
// completed) and a sort order.
// Visibility: any active member of the project's workspace.
//
// `archived` and `completed` are independent inclusion toggles, both
// default false (archived AND completed tasks hidden — the typical
// kanban-view default). Setting either to true adds that group back.
func (r *Resources) HandleGetTasks(ctx context.Context, in GetTasksInput) (route.Response, error) {
	p, restErr := r.loadProjectInWorkspace(ctx, in.ID, in.WorkspaceID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, authctx.GetUserID(ctx)); restErr != nil {
		return route.Response{}, restErr
	}

	params, errParams := r.getTasksParams(ctx, in, p)
	if errParams != nil {
		return route.Response{}, errParams
	}

	var (
		list  []ListedTaskOutput
		total int64
		err   error
	)
	if in.SubTasks == subTasksNested {
		if in.ParentTask.Valid {
			return route.Response{}, resterrors.NewInvalidRequest(
				locale.Get(ctx).Get("sub_tasks=nested cannot be combined with parent_task"),
			)
		}
		list, total, err = r.nestedTaskOutputs(ctx, p, params)
	} else {
		var tasks []module.Task
		if tasks, total, err = r.projects.ListTasks(ctx, params); err != nil {
			return route.Response{}, fmt.Errorf("failed to list tasks: %w", err)
		}
		var flat []TaskOutput
		flat, err = r.taskOutputs(ctx, p, tasks...)
		list = make([]ListedTaskOutput, 0, len(flat))
		for _, t := range flat {
			list = append(list, ListedTaskOutput{TaskOutput: t})
		}
	}
	if err != nil {
		return route.Response{}, err
	}
	resp, restErr := route.MakePaginatedResponse(
		ctx,
		ListedTasksOutput{List: list},
		int64(len(list)),
		in.Offset(),
		total,
	)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetTasksRoute registers GET /{id}/tasks.
func (r *Resources) RegisterGetTasksRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{id}/tasks", r.HandleGetTasks,
		route.WithPagination(),
		route.WithPaginatedResponse(&ListedTasksOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "Tasks of the project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List tasks of a project")),
		route.WithScope("tasks:read"),
	)
}

// subTasksNested is the sub_tasks value that nests matching sub-tasks
// under their parents.
const subTasksNested = "nested"

// getTasksParams maps the filters of a task listing onto the module's.
func (r *Resources) getTasksParams(
	ctx context.Context,
	in GetTasksInput,
	p module.Project,
) (module.ListTasksParams, error) {
	params := module.ListTasksParams{
		Project:       in.ID,
		TopLevelOnly:  in.TopLevelOnly,
		Archived:      in.Archived,
		ArchivedOnly:  in.ArchivedOnly,
		Completed:     in.Completed,
		CompletedOnly: in.CompletedOnly,
		ExcludeClosed: in.ExcludeClosed,
		WithSubTasks:  in.WithSubTasks,
		// Only read by the nested listing.
		SubTasksCompleted: in.SubTasksCompleted,
		Order:             module.ListTasksOrder(in.Order),
		OrderDesc:         in.OrderDesc,
		Limit:             in.Limit(),
		Offset:            in.Offset(),
	}
	if in.ParentTask.Valid {
		id := in.ParentTask.IDV7
		params.ParentTask = &id
	}
	if in.Name != "" {
		params.Name = &in.Name
	}
	if len(in.Assignee) > 0 {
		params.Assignee = in.Assignee
	}
	if in.Assigned != nil {
		params.Assigned = in.Assigned
	}
	if len(in.Status) > 0 {
		params.Status = in.Status
	}
	if in.WithStatus != nil {
		params.WithStatus = in.WithStatus
	}
	// Disabled milestones and sprints are hidden: their filters are ignored.
	if p.MilestonesEnabled() {
		params.Milestone = in.Milestone
		params.WithMilestone = in.WithMilestone
	}
	if settings := p.Sprints(); settings.Enabled {
		sprints, filterErr := parseSprintFilter(ctx, in.Sprint, settings.Current)
		if filterErr != nil {
			return module.ListTasksParams{}, filterErr
		}
		params.Sprint = sprints
		params.WithSprint = in.WithSprint
	}
	filter, err := labelsrest.Filter(in.Labels, in.HasLabel, in.HasLabelValue, r.categoriesOf(ctx, in.ID))
	if err != nil {
		return module.ListTasksParams{}, labelsrest.Error(ctx, err)
	}
	params.Labels = filter
	if in.WithDue != nil {
		params.WithDue = in.WithDue
	}
	if in.DueAfter != nil {
		params.DueAfter = in.DueAfter
	}
	if in.DueBefore != nil {
		params.DueBefore = in.DueBefore
	}

	return params, nil
}

// nestedTaskOutputs lists top-level tasks with their matching sub-tasks
// (see [module.Instance.ListTasksNested]).
func (r *Resources) nestedTaskOutputs(
	ctx context.Context,
	p module.Project,
	params module.ListTasksParams,
) ([]ListedTaskOutput, int64, error) {
	nested, total, err := r.projects.ListTasksNested(ctx, params)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list nested tasks: %w", err)
	}
	tasks := make([]module.Task, 0, len(nested))
	for _, n := range nested {
		tasks = append(tasks, n.Task)
		tasks = append(tasks, n.SubTasks...)
	}
	all, err := r.taskOutputs(ctx, p, tasks...)
	if err != nil {
		return nil, 0, err
	}
	list := make([]ListedTaskOutput, 0, len(nested))
	k := 0
	for _, n := range nested {
		list = append(list, ListedTaskOutput{
			TaskOutput: all[k],
			Matches:    new(n.Matches),
			SubTasks:   all[k+1 : k+1+len(n.SubTasks)],
		})
		k += 1 + len(n.SubTasks)
	}
	return list, total, nil
}
