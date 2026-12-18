package projects

import (
	"context"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/labels"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// MyTasksPageSize is the default page size of the caller's tasks.
const MyTasksPageSize = 50

// HandleGetMyTasks lists the caller's open tasks across the projects of the
// session workspace they are a member of, each with its project.
func (r *Resources) HandleGetMyTasks(ctx context.Context, in GetMyTasksInput) (route.Response, error) {
	tasks, total, err := r.projects.MyTasks(ctx, module.MyTasksParams{
		Workspace: in.WorkspaceID, User: in.User.ID(), DueBefore: in.DueBefore, CurrentSprint: in.Sprint == "current",
		Limit: in.LimitOr(MyTasksPageSize), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, err
	}
	list, err := r.crossProjectTasks(ctx, tasks)
	if err != nil {
		return route.Response{}, err
	}
	out := MyTasksOutput{List: list}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterGetMyTasksRoute registers GET /tasks/mine.
func (r *Resources) RegisterGetMyTasksRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/tasks/mine",
		r.HandleGetMyTasks,
		route.WithPagination(),
		route.WithResponse(http.StatusOK, &MyTasksOutput{},
			loc.GetDC(route.SPECS_DOC_DOMAIN, "response", "The caller's open tasks, each with its project")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my open tasks")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the tasks assigned to the caller in the projects of the session workspace they are a member of: neither completed nor archived, archived projects left out, 50 a page by default (100 at most). By due date: overdue first (oldest first), then due today, then later; then the tasks without a due date, those of their project's current sprint first, by position. due_before keeps the tasks due before a moment; sprint=current those of their project's current sprint. Each task comes as the other task lists give it, but for project: its id, name and slug.",
		)),
		route.WithScope("tasks:read"),
	)
}

// crossProjectTasks writes tasks listed across projects, each with its
// project: the labels of their projects, and their apps, read once.
func (r *Resources) crossProjectTasks(ctx context.Context, tasks []module.MyTask) ([]MyTaskOutput, error) {
	seen := map[types.IDV7]bool{}
	projects := make([]types.IDV7, 0, len(tasks))
	for _, t := range tasks {
		if !seen[t.Project.ID] {
			seen[t.Project.ID] = true
			projects = append(projects, t.Project.ID)
		}
	}
	categories := map[types.IDV7][]labels.Category{}
	if len(projects) > 0 {
		var err error
		if categories, err = r.projects.ProjectsLabelCategories(ctx, projects); err != nil {
			return nil, err
		}
	}
	out := make([]MyTaskOutput, 0, len(tasks))
	marks := make([]*viaapp.Mark, 0, 2*len(tasks))
	for _, t := range tasks {
		task := MyTaskOutput{
			TaskOutput: taskOutput(t.Task, t.Project.MilestonesEnabled, t.Project.SprintsEnabled,
				categories[t.Project.ID]),
			Project: ProjectRefOutput{ID: t.Project.ID, Name: t.Project.Name, Slug: t.Project.Slug},
		}
		task.Parent = taskParentOutput(t.Parent)
		out = append(out, task)
		marks = append(marks, t.CreatedViaApp, t.UpdatedViaApp)
	}
	apps := r.apps.Outputs(ctx, marks...)
	for k := range out {
		out[k].CreatedViaApp, out[k].UpdatedViaApp = apps[2*k], apps[2*k+1]
	}
	return out, nil
}
