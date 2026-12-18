package projects

import (
	"context"
	"errors"
	"net/http"

	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// SearchTasksPageSize is the default page size of a task search.
const SearchTasksPageSize = 20

// HandleSearchTasks finds the tasks the caller can read, across the
// projects of the session workspace, whose title and description hold the
// words looked for, best first.
func (r *Resources) HandleSearchTasks(ctx context.Context, in SearchTasksInput) (route.Response, error) {
	found, total, err := r.projects.SearchTasks(ctx, actor(in.Workspace, in.User.ID()), module.SearchTasksParams{
		Workspace: in.WorkspaceID, Query: in.Query, OpenOnly: in.Open,
		Limit: in.LimitOr(SearchTasksPageSize), Offset: in.Offset(),
	})
	if errors.Is(err, module.ErrInvalidSearch) {
		return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("search for at least one word"))
	}
	if err != nil {
		return route.Response{}, err
	}
	tasks := make([]module.MyTask, len(found))
	for k, f := range found {
		tasks[k] = f.MyTask
	}
	list, err := r.crossProjectTasks(ctx, tasks)
	if err != nil {
		return route.Response{}, err
	}
	out := FoundTasksOutput{List: make([]FoundTaskOutput, len(list))}
	for k, t := range list {
		out.List[k] = FoundTaskOutput{MyTaskOutput: t, Excerpt: found[k].Excerpt}
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// RegisterSearchTasksRoute registers GET /tasks/search.
func (r *Resources) RegisterSearchTasksRoute(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/tasks/search",
		r.HandleSearchTasks,
		route.WithPagination(),
		route.WithPaginatedResponse(
			&FoundTasksOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The tasks found, best first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Search tasks")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Finds the tasks the caller can read, across the projects of the session workspace (public projects, the private ones they are a member of, all of them for a workspace admin), whose title and latest description text hold, together, words starting with each word looked for, case and accents ignored; a number (123 or #123) also finds that task. Completed, closed and archived tasks, and those of archived projects, are found too, after the open ones, unless open=true. Order: the task with that number, then the tasks whose title matches, then open tasks, then the latest updated. 20 a page by default (100 at most). Each task comes as the caller's tasks list gives it (its project's id, name and slug), with an excerpt of its description when the description holds one of the words.",
		)),
		route.WithScope("tasks:read"),
	)
}
