package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// ListProjectsInput filters the projects.
type ListProjectsInput struct {
	Name     string `json:"name,omitempty"     jsonschema:"words of the project's name"`
	Archived bool   `json:"archived,omitempty" jsonschema:"list archived projects too"`
	Group    string `json:"group,omitempty"    jsonschema:"only the projects of this project group (its id, see list_project_groups), or none for the projects in no group"`
	Limit    int    `json:"limit,omitempty"    jsonschema:"how many projects to return, 20 by default, 100 at most"`
	Offset   int    `json:"offset,omitempty"   jsonschema:"how many projects to skip, for the next page"`
}

// ListProjectsOutput is a page of projects.
type ListProjectsOutput struct {
	Projects []Project `json:"projects"`
	Total    int64     `json:"total"    jsonschema:"how many projects match, all pages included"`
}

// GetProjectInput designates a project.
type GetProjectInput struct {
	Project string `json:"project" jsonschema:"the project's id"`
}

// Project is a project of the workspace.
type Project struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description,omitempty"`
	Private     bool       `json:"private"               jsonschema:"only its members (and workspace admins) see a private project"`
	ArchivedAt  *time.Time `json:"archived_at,omitempty" jsonschema:"set when the project is archived: read-only"`
	OpenTasks   int64      `json:"open_tasks"`
	Members     int64      `json:"members"`
	// Group and StatusesFromGroup tell the project's group.
	Group             *ProjectGroupRef `json:"group,omitempty"               jsonschema:"the project group the project is in, absent when none: its members and admins are the project's too, and it shares its label categories"`
	StatusesFromGroup bool             `json:"statuses_from_group,omitempty" jsonschema:"the project uses its group's task statuses, changed in the group, instead of its own"`
}

// ListTasksInput filters the tasks of a project.
type ListTasksInput struct {
	Project       string   `json:"project"                  jsonschema:"the project's id"`
	Query         string   `json:"query,omitempty"          jsonschema:"words of the task's name, or its number like #123"`
	Statuses      []string `json:"statuses,omitempty"       jsonschema:"status names or ids (from list_task_statuses), todo for tasks without status; several match any of them, todo included"`
	Assignees     []string `json:"assignees,omitempty"      jsonschema:"user ids of the assignees"`
	Unassigned    bool     `json:"unassigned,omitempty"     jsonschema:"only tasks nobody is assigned to; with assignees, those and the tasks of these users"`
	Labels        string   `json:"labels,omitempty"         jsonschema:"a label filter: category::value, and, or, not, parentheses, category::[a, b] for any of them, category::* for any value, category::!* for none (see list_labels)"`
	Milestones    []string `json:"milestones,omitempty"     jsonschema:"milestone names or ids (from list_milestones), or none for tasks without milestone; several match any of them, none included"`
	Sprints       []string `json:"sprints,omitempty"        jsonschema:"sprint numbers, current, next, or none for tasks planned in no sprint; several match any of them, none included"`
	Parent        string   `json:"parent,omitempty"         jsonschema:"only the sub-tasks of this task (id or number like #123)"`
	TopLevelOnly  bool     `json:"top_level_only,omitempty" jsonschema:"leave sub-tasks out"`
	SubTasks      string   `json:"sub_tasks,omitempty"      jsonschema:"nested to list top-level tasks only, each with its sub-tasks matching the filters in matching_sub_tasks; a task is listed when it or one of its sub-tasks matches (matches false then); sub-tasks match milestones and sprints by their parent's; not with parent"`
	DueAfter      string   `json:"due_after,omitempty"      jsonschema:"only tasks due after this date (RFC 3339 or YYYY-MM-DD)"`
	DueBefore     string   `json:"due_before,omitempty"     jsonschema:"only tasks due before this date (RFC 3339 or YYYY-MM-DD)"`
	Completed     bool     `json:"completed,omitempty"      jsonschema:"list completed tasks too"`
	CompletedOnly bool     `json:"completed_only,omitempty" jsonschema:"list only completed tasks"`
	ExcludeClosed bool     `json:"exclude_closed,omitempty" jsonschema:"leave closed tasks out: a closed task is done without being completed, and completed and completed_only list it otherwise"`
	Archived      bool     `json:"archived,omitempty"       jsonschema:"list archived tasks too"`
	ArchivedOnly  bool     `json:"archived_only,omitempty"  jsonschema:"list only archived tasks; completed ones stay out unless completed"`
	WithSubTasks  *bool    `json:"with_sub_tasks,omitempty" jsonschema:"true for only tasks with sub-tasks (archived sub-tasks left out), false for only tasks without; with sub_tasks nested, the top-level tasks only; ignored with parent"`
	Order         string   `json:"order,omitempty"          jsonschema:"created (the default; position with parent), name, assignee, due_date, done_at or position (the board's manual order)"`
	Desc          bool     `json:"desc,omitempty"           jsonschema:"reverse the order; created is newest first unless desc"`
	Limit         int      `json:"limit,omitempty"          jsonschema:"how many tasks to return, 20 by default, 100 at most"`
	Offset        int      `json:"offset,omitempty"         jsonschema:"how many tasks to skip, for the next page"`
}

// ListTasksOutput is a page of tasks.
type ListTasksOutput struct {
	Tasks []ListedTask `json:"tasks"`
	Total int64        `json:"total" jsonschema:"how many tasks match, all pages included"`
}

// ListedTask is a task of list_tasks. Matches and MatchingSubTasks are
// only given with sub_tasks nested.
type ListedTask struct {
	Task

	Matches          *bool  `json:"matches,omitempty"            jsonschema:"with sub_tasks nested: false when the task is listed only because some of its sub-tasks match"`
	MatchingSubTasks []Task `json:"matching_sub_tasks,omitempty" jsonschema:"with sub_tasks nested: the sub-tasks matching the filters, in their manual order"`
}

// GetTaskInput designates a task.
type GetTaskInput struct {
	Task string `json:"task" jsonschema:"the task's id, or its number like #123"`
}

// Task is a task of a project.
type Task struct {
	ID            string     `json:"id"`
	Number        string     `json:"number"                    jsonschema:"how people name the task, like #123"`
	Project       string     `json:"project"`
	Parent        string     `json:"parent,omitempty"          jsonschema:"the id of the task this one is a sub-task of"`
	Name          string     `json:"name"`
	Status        TaskStatus `json:"status"`
	Assignee      *UserRef   `json:"assignee,omitempty"`
	DueDate       *time.Time `json:"due_date,omitempty"`
	Labels        []string   `json:"labels,omitempty"          jsonschema:"the task's labels, as category::value"`
	Milestone     *Ref       `json:"milestone,omitempty"`
	Sprint        *int32     `json:"sprint,omitempty"          jsonschema:"the number of the sprint the task is planned in"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"    jsonschema:"when the task was done: completed, or closed when closed"`
	Closed        bool       `json:"closed,omitempty"          jsonschema:"the task is closed: done without being completed"`
	ArchivedAt    *time.Time `json:"archived_at,omitempty"`
	SubTasks      int64      `json:"sub_tasks,omitempty"       jsonschema:"how many sub-tasks the task has, archived ones left out (so none for an archived task); absent when none"`
	SubTasksDone  int64      `json:"sub_tasks_done,omitempty"  jsonschema:"how many of its sub-tasks are completed, archived ones left out; absent when none"`
	CreatedBy     *UserRef   `json:"created_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	CreatedViaApp string     `json:"created_via_app,omitempty" jsonschema:"the AI app the task was created with, through MCP, acting as created_by; absent when created in BusyPeople"`
	UpdatedViaApp string     `json:"updated_via_app,omitempty" jsonschema:"the AI app of the task's last change, through MCP; absent when a member made it in BusyPeople"`
	// ParentTask, Children and Description are only given for one task.
	ParentTask  *TaskRef  `json:"parent_task,omitempty" jsonschema:"the task this one is a sub-task of"`
	Children    []TaskRef `json:"children,omitempty"    jsonschema:"the sub-tasks, in their manual order (archived ones left out)"`
	Description string    `json:"description,omitempty" jsonschema:"the task's description, in Markdown"`
}

// TaskRef names a task.
type TaskRef struct {
	ID        string `json:"id"`
	Number    string `json:"number"`
	Name      string `json:"name"`
	Status    string `json:"status,omitempty"`
	Completed bool   `json:"completed,omitempty" jsonschema:"the task is done: completed, or closed when closed"`
	Closed    bool   `json:"closed,omitempty"`
}

// ListTaskStatusesInput designates a project.
type ListTaskStatusesInput struct {
	Project string `json:"project" jsonschema:"the project's id"`
}

// ListTaskStatusesOutput are the statuses of a project.
type ListTaskStatusesOutput struct {
	Statuses []TaskStatus `json:"statuses"`
}

// TaskStatus is a column of a project's tasks.
type TaskStatus struct {
	ID        string `json:"id"              jsonschema:"the status id, or todo for the implicit first status"`
	Name      string `json:"name"`
	Scope     string `json:"scope,omitempty" jsonschema:"project for a status of the project's own, group for one of its group's, which the project uses (changed in the group); absent for todo"`
	Completes bool   `json:"completes"       jsonschema:"a task moved to this status is completed, and reopened when it leaves it for one that does not complete"`
}

// CreateTaskInput describes a new task.
type CreateTaskInput struct {
	Project     string   `json:"project"               jsonschema:"the project's id"`
	Name        string   `json:"name"                  jsonschema:"the task's name, 256 characters at most"`
	Description string   `json:"description,omitempty" jsonschema:"the task's description, in rich Markdown (headings, checklists and their {task=...} links, tables, Mermaid diagrams, callouts...: see the server instructions)"`
	Parent      string   `json:"parent,omitempty"      jsonschema:"the task this one is a sub-task of (id or number like #123)"`
	Status      string   `json:"status,omitempty"      jsonschema:"a status name or id from list_task_statuses; todo by default"`
	Assignee    string   `json:"assignee,omitempty"    jsonschema:"the user id of the assignee, a project member"`
	DueDate     string   `json:"due_date,omitempty"    jsonschema:"when the task is due (RFC 3339 or YYYY-MM-DD)"`
	Labels      []string `json:"labels,omitempty"      jsonschema:"labels, as category::value (see list_labels)"`
	Milestone   string   `json:"milestone,omitempty"   jsonschema:"a milestone name or id (see list_milestones); top-level tasks only"`
	Sprint      string   `json:"sprint,omitempty"      jsonschema:"a sprint number, current or next (see list_sprints); top-level tasks only"`
	SubTasks    []string `json:"sub_tasks,omitempty"   jsonschema:"names of sub-tasks to create with the task, in order"`
}

// UpdateTaskInput changes a task: only the fields given change.
type UpdateTaskInput struct {
	Task         string    `json:"task"                    jsonschema:"the task's id, or its number like #123"`
	Name         *string   `json:"name,omitempty"          jsonschema:"the new name"`
	Description  *string   `json:"description,omitempty"   jsonschema:"the new description, in rich Markdown (see the server instructions): it replaces the whole description"`
	Status       *string   `json:"status,omitempty"        jsonschema:"a status name or id from list_task_statuses, or todo"`
	Assignee     *string   `json:"assignee,omitempty"      jsonschema:"the user id of the new assignee, or an empty string to unassign"`
	DueDate      *string   `json:"due_date,omitempty"      jsonschema:"the new due date (RFC 3339 or YYYY-MM-DD), or an empty string to clear it"`
	Labels       *[]string `json:"labels,omitempty"        jsonschema:"all the task's labels, as category::value: they replace the current ones (an empty list removes them)"`
	AddLabels    []string  `json:"add_labels,omitempty"    jsonschema:"labels to add, as category::value"`
	RemoveLabels []string  `json:"remove_labels,omitempty" jsonschema:"labels to remove, as category::value"`
	Milestone    *string   `json:"milestone,omitempty"     jsonschema:"a milestone name or id, or an empty string to clear it"`
	Sprint       *string   `json:"sprint,omitempty"        jsonschema:"a sprint number, current or next, or an empty string to take the task out of its sprint"`
	Completed    *bool     `json:"completed,omitempty"     jsonschema:"mark the task completed, or not"`
	// CompleteSubTasks goes with Completed true.
	CompleteSubTasks bool  `json:"complete_sub_tasks,omitempty" jsonschema:"with completed true, also complete the task's open sub-tasks"`
	Closed           *bool `json:"closed,omitempty"             jsonschema:"close the task (done without being completed, whatever its status; a completed task becomes closed), or reopen a closed task; not with completed"`
	// CloseSubTasks goes with Closed true.
	CloseSubTasks bool    `json:"close_sub_tasks,omitempty" jsonschema:"with closed true, also close the task's open sub-tasks"`
	Archived      *bool   `json:"archived,omitempty"        jsonschema:"archive the task (hidden from the board, kept), or restore it; a task's sub-tasks are archived and restored with it"`
	Comment       *string `json:"comment,omitempty"         jsonschema:"a comment to add to the task, in rich Markdown (paragraphs, lists, quotes, code blocks, mentions, links and text marks; no headings or tables): it opens a thread on the task, tied to the status change, completion, closing or archiving this update makes, if any; saved with the update or not at all"`
}

// todoStatus is how tools name a task without status.
const todoStatus = "todo"

// Scopes of a task status (TaskStatus.Scope).
const (
	statusScopeProject = "project"
	statusScopeGroup   = "group"
)

// registerProjectTools adds the tools on projects and tasks.
func (h *Handler) registerProjectTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:        "list_projects",
		title:       "List projects",
		description: "Lists the projects of the workspace the user can see, by name, maybe those of a project group.",
	}, h.listProjects)
	addTool(h, full, read, toolSpec{
		name:        "get_project",
		title:       "Get a project",
		description: "Gets a project by id: its name, description, group, and counts of members and open tasks.",
	}, h.getProject)
	addTool(h, full, read, toolSpec{
		name:  "list_tasks",
		title: "List tasks",
		description: "Lists the tasks of a project, newest first by default, with filters on name or number, " +
			"status, assignee, labels, milestone, sprint, parent task and due date, and a choice of order. " +
			"Completed and archived tasks are left out unless asked.",
	}, h.listTasks)
	addTool(h, full, read, toolSpec{
		name:  "search_tasks",
		title: "Search tasks",
		description: "Searches the tasks the user can read across all the projects of the workspace, by words " +
			"of their titles and descriptions, or by number: the task with that number first, then title " +
			"matches, then open tasks, then the latest updated. Completed, closed and archived tasks are " +
			"found too, after the open ones, unless open is set.",
	}, h.searchTasks)
	addTool(h, full, read, toolSpec{
		name:  "get_task",
		title: "Get a task",
		description: "Gets a task by id or by number (#123): its fields, labels, milestone, sprint, parent, " +
			"sub-tasks and its description in Markdown.",
	}, h.getTask)
	addTool(h, full, read, toolSpec{
		name:  "list_task_statuses",
		title: "List task statuses",
		description: "Lists the statuses (columns) of a project's tasks, todo first, and which ones complete the " +
			"tasks moved to them.",
	}, h.listTaskStatuses)
	addTool(h, full, read, toolSpec{
		name:  "create_task",
		title: "Create a task",
		description: "Creates a task in a project the user is a member of, with an optional rich Markdown " +
			"description, status, assignee (a project member), due date, labels, milestone, sprint and " +
			"parent task, and maybe its sub-tasks. Created in a status that completes (see " +
			"list_task_statuses), it is completed at once.",
		write: true,
	}, h.createTask)
	addTool(h, full, read, toolSpec{
		name:  "update_task",
		title: "Update a task",
		description: "Changes a task: name, rich Markdown description (replaced as a whole), status, assignee, " +
			"due date, labels (replaced, added or removed), milestone, sprint, completion (with its open " +
			"sub-tasks, if asked) or archiving (its sub-tasks go and come back with it), with a comment " +
			"explaining the change. Only the fields given change. A status that completes (see " +
			"list_task_statuses) completes the task, and leaving it for one that does not reopens it. To add " +
			"sub-tasks, use create_task with a parent.",
		write:       true,
		destructive: true,
	}, h.updateTask)
	h.registerProjectUpdateTools(full, read)
	h.registerGroupTools(full, read)
	h.registerPlanningTools(full, read)
	h.registerTaskCommentTools(full, read)
}

func (h *Handler) listProjects(
	ctx context.Context,
	c *Caller,
	in ListProjectsInput,
) (ListProjectsOutput, *oauth.Target, error) {
	params := projects.ListParams{
		Workspace:              c.Workspace.ID(),
		Caller:                 c.User.ID(),
		CallerIsWorkspaceAdmin: c.Admin,
		Archived:               projects.ArchivedHide,
	}
	if in.Archived {
		params.Archived = projects.ArchivedShow
	}
	if name := strings.TrimSpace(in.Name); name != "" {
		params.Name = &name
	}
	switch group := strings.TrimSpace(in.Group); {
	case group == "":
	case strings.EqualFold(group, groupNone):
		params.WithoutGroup = true
	default:
		id, err := parseID("group", group)
		if err != nil {
			return ListProjectsOutput{}, nil, err
		}
		params.Group = &id
	}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	list, total, err := h.projects.List(ctx, params)
	if err != nil {
		return ListProjectsOutput{}, nil, fmt.Errorf("failed to list projects: %w", err)
	}
	out := ListProjectsOutput{Total: total}
	if out.Projects, err = h.projectsOut(ctx, c, list); err != nil {
		return ListProjectsOutput{}, nil, err
	}
	return out, nil, nil
}

func (h *Handler) getProject(ctx context.Context, c *Caller, in GetProjectInput) (Project, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return Project{}, nil, err
	}
	out, err := h.projectWithGroup(ctx, c, p)
	if err != nil {
		return Project{}, nil, err
	}
	return out, projectTarget(p), nil
}

func (h *Handler) listTasks(ctx context.Context, c *Caller, in ListTasksInput) (ListTasksOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return ListTasksOutput{}, nil, err
	}
	refs := h.newTaskRefs(p)
	params, err := h.listTasksParams(ctx, c, refs, in)
	if err != nil {
		return ListTasksOutput{}, nil, err
	}
	people := h.newPeople(ctx, c)
	switch strings.TrimSpace(in.SubTasks) {
	case "":
	case subTasksNested:
		if params.ParentTask != nil {
			return ListTasksOutput{}, nil, Invalid("sub_tasks nested cannot be combined with parent")
		}
		nested, total, nerr := h.projects.ListTasksNested(ctx, params)
		if nerr != nil {
			return ListTasksOutput{}, nil, projectError(nerr)
		}
		out := ListTasksOutput{Tasks: make([]ListedTask, 0, len(nested)), Total: total}
		for _, n := range nested {
			t := ListedTask{Task: taskOut(ctx, n.Task, refs, people)}
			t.Matches = new(n.Matches)
			for _, st := range n.SubTasks {
				t.MatchingSubTasks = append(t.MatchingSubTasks, taskOut(ctx, st, refs, people))
			}
			out.Tasks = append(out.Tasks, t)
		}
		return out, projectTarget(p), nil
	default:
		return ListTasksOutput{}, nil, Invalid("sub_tasks is nested, or absent: %q", in.SubTasks)
	}
	tasks, total, err := h.projects.ListTasks(ctx, params)
	if err != nil {
		return ListTasksOutput{}, nil, projectError(err)
	}
	out := ListTasksOutput{Tasks: make([]ListedTask, 0, len(tasks)), Total: total}
	for _, t := range tasks {
		out.Tasks = append(out.Tasks, ListedTask{Task: taskOut(ctx, t, refs, people)})
	}
	return out, projectTarget(p), nil
}

// subTasksNested is the list_tasks sub_tasks value that nests matching
// sub-tasks under their parents.
const subTasksNested = "nested"

func (h *Handler) getTask(ctx context.Context, c *Caller, in GetTaskInput) (Task, *oauth.Target, error) {
	p, t, err := h.visibleTask(ctx, c, in.Task)
	if err != nil {
		return Task{}, nil, err
	}
	out, err := h.fullTaskOut(ctx, c, p, t, h.newTaskRefs(p))
	if err != nil {
		return Task{}, nil, err
	}
	if t.DescriptionDocument.Valid {
		if out.Description, err = h.contentMarkdown(ctx, c, t.DescriptionDocument.IDV7); err != nil {
			return Task{}, nil, err
		}
	}
	return out, taskTarget(t), nil
}

func (h *Handler) listTaskStatuses(
	ctx context.Context,
	c *Caller,
	in ListTaskStatusesInput,
) (ListTaskStatusesOutput, *oauth.Target, error) {
	p, err := h.visibleProject(ctx, c, in.Project)
	if err != nil {
		return ListTaskStatusesOutput{}, nil, err
	}
	list, err := h.projects.ListTaskStatuses(ctx, p.ID())
	if err != nil {
		return ListTaskStatusesOutput{}, nil, projectError(err)
	}
	out := ListTaskStatusesOutput{Statuses: []TaskStatus{{ID: todoStatus, Name: "To do"}}}
	for _, s := range list {
		scope := statusScopeProject
		if !s.Group.Zero() {
			scope = statusScopeGroup
		}
		out.Statuses = append(out.Statuses, TaskStatus{
			ID: s.ID.String(), Name: s.Name, Scope: scope, Completes: s.Completes,
		})
	}
	return out, projectTarget(p), nil
}

func (h *Handler) createTask(ctx context.Context, c *Caller, in CreateTaskInput) (Task, *oauth.Target, error) {
	p, err := h.changeableProject(ctx, c, in.Project)
	if err != nil {
		return Task{}, nil, err
	}
	refs := h.newTaskRefs(p)
	params, err := h.createTaskParams(ctx, c, p, refs, in)
	if err != nil {
		return Task{}, nil, err
	}
	subTasks := make([]string, 0, len(in.SubTasks))
	for _, name := range in.SubTasks {
		if name = strings.TrimSpace(name); name != "" {
			subTasks = append(subTasks, name)
		}
	}
	if len(subTasks) > MaxLimit {
		return Task{}, nil, Invalid("sub_tasks: %d at most", MaxLimit)
	}
	ownTx, tx, err := db.EnsureTx(ctx, h.db, nil)
	if err != nil {
		return Task{}, nil, fmt.Errorf("failed to begin a transaction: %w", err)
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, h.logger)
	if strings.TrimSpace(in.Description) != "" {
		doc, derr := h.createDescription(ctx, c, p.ID(), documents.ProfileTaskDescription, in.Description, tx[0])
		if derr != nil {
			return Task{}, nil, derr
		}
		params.DescriptionDocument = &doc
	}
	t, err := h.projects.CreateTask(ctx, params, tx...)
	if err != nil {
		return Task{}, nil, projectError(err)
	}
	// In the order given, numbers included: each goes after the previous.
	for _, name := range subTasks {
		if _, err = h.projects.CreateTask(ctx, projects.CreateTaskParams{
			Project: p.ID(), ParentTask: new(t.ID), Name: name, Actor: new(c.User.ID()), Last: true,
		}, tx...); err != nil {
			return Task{}, nil, projectError(err)
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Task{}, nil, fmt.Errorf("failed to commit the task: %w", err)
	}
	t.SubTasksCount = int64(len(subTasks))
	out, err := h.fullTaskOut(ctx, c, p, t, refs)
	if err != nil {
		return Task{}, nil, err
	}
	return out, taskTarget(t), nil
}

func (h *Handler) updateTask(ctx context.Context, c *Caller, in UpdateTaskInput) (Task, *oauth.Target, error) {
	p, t, err := h.visibleTask(ctx, c, in.Task)
	if err != nil {
		return Task{}, nil, err
	}
	if err = projects.RequireMemberToChange(ctx, p, h.projectActor(c)); err != nil {
		return Task{}, nil, projectError(err)
	}
	refs := h.newTaskRefs(p)
	params, err := h.updateTaskParams(ctx, c, p, refs, t, in)
	if err != nil {
		return Task{}, nil, err
	}
	if t, err = h.saveTask(ctx, c, p.ID(), t, in, params); err != nil {
		return Task{}, nil, err
	}
	out, err := h.fullTaskOut(ctx, c, p, t, refs)
	if err != nil {
		return Task{}, nil, err
	}
	return out, taskTarget(t), nil
}

// saveTask applies update_task's changes in one transaction: a restore
// first, so the other changes apply to a live task, and archiving last.
func (h *Handler) saveTask(
	ctx context.Context,
	c *Caller,
	project types.IDV7,
	t projects.Task,
	in UpdateTaskInput,
	params projects.UpdateTaskParams,
) (projects.Task, error) {
	ownTx, tx, err := db.EnsureTx(ctx, h.db, nil)
	if err != nil {
		return t, fmt.Errorf("failed to begin a transaction: %w", err)
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, h.logger)
	actor := new(c.User.ID())
	// activity is the last status change, completion or archiving made, for
	// the comment's thread.
	var activity types.NullIDV7
	keep := func(next projects.Task) projects.Task {
		if next.Activity.Valid {
			activity = next.Activity
		}
		next.Activity = activity
		return next
	}
	if in.Archived != nil && !*in.Archived && t.ArchivedAt != nil {
		if t, err = h.projects.SetTaskArchived(ctx, t.ID, false, actor, tx...); err != nil {
			return t, projectError(err)
		}
		t = keep(t)
	}
	if t, err = h.saveFields(ctx, c, project, t, in, params, tx[0]); err != nil {
		return t, err
	}
	t = keep(t)
	if t, err = h.setCompleted(ctx, t, in, actor, tx[0]); err != nil {
		return t, err
	}
	t = keep(t)
	if t, err = h.setClosed(ctx, t, in, actor, tx[0]); err != nil {
		return t, err
	}
	t = keep(t)
	if in.Archived != nil && *in.Archived && t.ArchivedAt == nil {
		if t, err = h.projects.SetTaskArchived(ctx, t.ID, true, actor, tx...); err != nil {
			return t, projectError(err)
		}
		t = keep(t)
	}
	if err = h.commentChange(ctx, c, t, in.Comment, tx[0]); err != nil {
		return t, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return t, fmt.Errorf("failed to commit the task: %w", err)
	}
	return t, nil
}

// saveFields applies update_task's description and field changes; the
// task it returns carries the status activity of a status change.
func (h *Handler) saveFields(
	ctx context.Context,
	c *Caller,
	project types.IDV7,
	t projects.Task,
	in UpdateTaskInput,
	params projects.UpdateTaskParams,
	tx pgx.Tx,
) (projects.Task, error) {
	if in.Description != nil {
		if err := h.saveDescription(ctx, c, project, t, *in.Description, &params, tx); err != nil {
			return t, err
		}
	}
	switch {
	case changes(params):
		out, err := h.projects.UpdateTask(ctx, t.ID, params, tx)
		if err != nil {
			return t, projectError(err)
		}
		return out, nil
	case in.Description != nil:
		// The description lives in a document: its new version marks the
		// task (update time, app), read again for the answer.
		out, err := h.projects.GetTask(ctx, t.ID, tx)
		if err != nil {
			return t, projectError(err)
		}
		return out, nil
	}
	return t, nil
}

// commentChange opens a thread on a task with a tool's comment, in the
// transaction of the change: on the status change, completion or
// archiving the call made last, if any (`t.Activity`).
func (h *Handler) commentChange(ctx context.Context, c *Caller, t projects.Task, comment *string, tx pgx.Tx) error {
	if comment == nil || strings.TrimSpace(*comment) == "" {
		return nil
	}
	blocks, err := h.markdownBlocks(ctx, c, *comment)
	if err != nil {
		return err
	}
	params := documents.CreateTaskThreadParams{
		Workspace: c.Workspace.ID(), Task: t, Body: blocks, Actor: c.User.ID(),
	}
	if t.Activity.Valid {
		params.Activity = new(t.Activity.IDV7)
	}
	if _, err = h.documents.CreateTaskThread(ctx, params, tx); err != nil {
		return documentError(err)
	}
	return nil
}

// setCompleted applies update_task's completion: with its open sub-tasks
// when asked, even for a task already completed. Completing a closed task
// moves it to completed; `completed: false` leaves a closed task closed.
func (h *Handler) setCompleted(
	ctx context.Context,
	t projects.Task,
	in UpdateTaskInput,
	actor *types.IDV7,
	tx pgx.Tx,
) (projects.Task, error) {
	if in.Completed == nil {
		return t, nil
	}
	var err error
	switch {
	case *in.Completed && in.CompleteSubTasks:
		t, err = h.projects.CompleteTaskWithSubTasks(ctx, t.ID, actor, tx)
	case *in.Completed != (t.CompletedAt != nil && !t.Closed):
		t, err = h.projects.SetTaskCompleted(ctx, t.ID, *in.Completed, actor, tx)
	}
	if err != nil {
		return t, projectError(err)
	}
	return t, nil
}

// setClosed applies update_task's closing: with its open sub-tasks when
// asked, even for a task already closed.
func (h *Handler) setClosed(
	ctx context.Context,
	t projects.Task,
	in UpdateTaskInput,
	actor *types.IDV7,
	tx pgx.Tx,
) (projects.Task, error) {
	if in.Closed == nil {
		return t, nil
	}
	var err error
	switch {
	case *in.Closed && in.CloseSubTasks:
		t, err = h.projects.CloseTaskWithSubTasks(ctx, t.ID, actor, tx)
	case *in.Closed != t.Closed:
		t, err = h.projects.SetTaskClosed(ctx, t.ID, *in.Closed, actor, tx)
	}
	if err != nil {
		return t, projectError(err)
	}
	return t, nil
}

// projectActor is the caller, for the project access rules.
func (h *Handler) projectActor(c *Caller) projects.Actor {
	return projects.Actor{User: c.User.ID(), Workspace: projects.Admin(c.Admin)}
}

// visibleProject finds a project the caller may see.
func (h *Handler) visibleProject(ctx context.Context, c *Caller, raw string) (projects.Project, error) {
	id, err := parseID("project", raw)
	if err != nil {
		return nil, err
	}
	p, err := h.projects.VisibleProject(ctx, h.projectActor(c), c.Workspace.ID(), id)
	if err != nil {
		return nil, projectError(err)
	}
	return p, nil
}

// changeableProject finds a project the caller may change: one they are a
// member of (or any, for a workspace admin), not archived.
func (h *Handler) changeableProject(ctx context.Context, c *Caller, raw string) (projects.Project, error) {
	p, err := h.visibleProject(ctx, c, raw)
	if err != nil {
		return nil, err
	}
	if err = projects.RequireMemberToChange(ctx, p, h.projectActor(c)); err != nil {
		return nil, projectError(err)
	}
	return p, nil
}

// adminProject finds a project the caller may plan: one they administer
// (or any, for a workspace admin), not archived.
func (h *Handler) adminProject(ctx context.Context, c *Caller, raw string) (projects.Project, error) {
	p, err := h.visibleProject(ctx, c, raw)
	if err != nil {
		return nil, err
	}
	if err = projects.RequireAdminToChange(ctx, p, h.projectActor(c)); err != nil {
		return nil, projectError(err)
	}
	return p, nil
}

// visibleTask finds a task the caller may see, by id or number.
func (h *Handler) visibleTask(ctx context.Context, c *Caller, raw string) (projects.Project, projects.Task, error) {
	id, err := h.taskID(ctx, c, "task", raw)
	if err != nil {
		return nil, projects.Task{}, err
	}
	p, t, err := h.projects.VisibleTask(ctx, h.projectActor(c), c.Workspace.ID(), id)
	if err != nil {
		return nil, projects.Task{}, projectError(err)
	}
	return p, t, nil
}

// taskID reads a task id or number; a number is looked up in the
// workspace.
func (h *Handler) taskID(ctx context.Context, c *Caller, field, raw string) (types.IDV7, error) {
	if n, ok := projects.ParseTaskNumber(raw); ok {
		t, err := h.projects.GetTaskByNumber(ctx, c.Workspace.ID(), n)
		if err != nil {
			return types.IDV7{}, projectError(err)
		}
		return t.ID, nil
	}
	id, err := types.NewIDV7(strings.TrimSpace(raw))
	if err != nil {
		return types.IDV7{}, Invalid("%s is neither a task id nor a number like #123: %q", field, raw)
	}
	return id, nil
}

// optionalTaskID reads an optional task id or number: nil when empty.
func (h *Handler) optionalTaskID(ctx context.Context, c *Caller, field, raw string) (*types.IDV7, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil //nolint:nilnil // no task given is no error
	}
	id, err := h.taskID(ctx, c, field, raw)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// fullTaskOut writes one task with its parent and sub-tasks, without its
// description.
func (h *Handler) fullTaskOut(
	ctx context.Context,
	c *Caller,
	p projects.Project,
	t projects.Task,
	refs *taskRefs,
) (Task, error) {
	if !t.ParentTask.Valid {
		// A task a change returns has no counts: read them now.
		var err error
		if t, _, err = h.projects.TaskFamily(ctx, t); err != nil {
			return Task{}, projectError(err)
		}
	}
	out := taskOut(ctx, t, refs, h.newPeople(ctx, c))
	if t.ParentTask.Valid {
		_, parent, err := h.projects.VisibleTask(ctx, h.projectActor(c), c.Workspace.ID(), t.ParentTask.IDV7)
		if err != nil {
			return Task{}, projectError(err)
		}
		out.ParentTask = new(taskRefOut(ctx, parent, refs))
	}
	if t.SubTasksCount == 0 {
		return out, nil
	}
	children, _, err := h.projects.ListTasks(ctx, projects.ListTasksParams{
		Project: p.ID(), ParentTask: new(t.ID), Completed: true, Order: projects.OrderTasksPosition, Limit: MaxLimit,
	})
	if err != nil {
		return Task{}, projectError(err)
	}
	out.Children = make([]TaskRef, 0, len(children))
	for _, child := range children {
		out.Children = append(out.Children, taskRefOut(ctx, child, refs))
	}
	return out, nil
}

// createTaskParams checks and converts what create_task was given.
func (h *Handler) createTaskParams(
	ctx context.Context,
	c *Caller,
	p projects.Project,
	refs *taskRefs,
	in CreateTaskInput,
) (projects.CreateTaskParams, error) {
	params := projects.CreateTaskParams{Project: p.ID(), Name: strings.TrimSpace(in.Name), Actor: new(c.User.ID())}
	var err error
	if params.ParentTask, err = h.optionalTaskID(ctx, c, "parent", in.Parent); err != nil {
		return params, err
	}
	if params.Status, err = refs.status(ctx, "status", in.Status); err != nil {
		return params, err
	}
	if params.Assignee, err = h.assignee(ctx, p, in.Assignee); err != nil {
		return params, err
	}
	if params.DueDate, err = parseOptionalTime("due_date", in.DueDate); err != nil {
		return params, err
	}
	if params.Labels, err = refs.labelValues(ctx, "labels", in.Labels); err != nil {
		return params, err
	}
	if strings.TrimSpace(in.Milestone) != "" {
		id, merr := refs.milestone(ctx, "milestone", in.Milestone)
		if merr != nil {
			return params, merr
		}
		params.Milestone = &id
	}
	if strings.TrimSpace(in.Sprint) != "" {
		n, serr := refs.sprint("sprint", in.Sprint)
		if serr != nil {
			return params, serr
		}
		params.Sprint = &n
	}
	return params, nil
}

// updateTaskParams checks and converts what update_task was given.
func (h *Handler) updateTaskParams(
	ctx context.Context,
	c *Caller,
	p projects.Project,
	refs *taskRefs,
	t projects.Task,
	in UpdateTaskInput,
) (projects.UpdateTaskParams, error) {
	params := projects.UpdateTaskParams{Actor: new(c.User.ID())}
	if in.Completed != nil && in.Closed != nil && (*in.Completed || *in.Closed) {
		return params, Invalid("completed and closed exclude each other: give one of them")
	}
	if in.Name != nil {
		params.Name = new(strings.TrimSpace(*in.Name))
	}
	if in.Status != nil {
		id, err := refs.status(ctx, "status", *in.Status)
		if err != nil {
			return params, err
		}
		params.Status = types.Patch[types.IDV7]{Set: true, Value: id}
	}
	if in.Assignee != nil {
		id, err := h.assignee(ctx, p, *in.Assignee)
		if err != nil {
			return params, err
		}
		params.Assignee = types.Patch[types.IDV7]{Set: true, Value: id}
	}
	if in.DueDate != nil {
		due, err := parseOptionalTime("due_date", *in.DueDate)
		if err != nil {
			return params, err
		}
		params.DueDate = types.Patch[time.Time]{Set: true, Value: due}
	}
	var err error
	if params.Milestone, params.Sprint, err = planningPatches(ctx, refs, in); err != nil {
		return params, err
	}
	params.Labels, err = updatedLabels(ctx, refs, t, in)
	return params, err
}

// planningPatches are the milestone and sprint changes of update_task.
func planningPatches(
	ctx context.Context,
	refs *taskRefs,
	in UpdateTaskInput,
) (types.Patch[types.IDV7], types.Patch[int32], error) {
	var milestone types.Patch[types.IDV7]
	var sprint types.Patch[int32]
	if in.Milestone != nil {
		milestone.Set = true
		if strings.TrimSpace(*in.Milestone) != "" {
			id, err := refs.milestone(ctx, "milestone", *in.Milestone)
			if err != nil {
				return milestone, sprint, err
			}
			milestone.Value = &id
		}
	}
	if in.Sprint != nil {
		sprint.Set = true
		if strings.TrimSpace(*in.Sprint) != "" {
			n, err := refs.sprint("sprint", *in.Sprint)
			if err != nil {
				return milestone, sprint, err
			}
			sprint.Value = &n
		}
	}
	return milestone, sprint, nil
}

// updatedLabels are the label values of a task after update_task: nil
// when its labels do not change.
func updatedLabels(ctx context.Context, refs *taskRefs, t projects.Task, in UpdateTaskInput) (*[]types.IDV7, error) {
	if in.Labels == nil && len(in.AddLabels) == 0 && len(in.RemoveLabels) == 0 {
		return nil, nil //nolint:nilnil // labels unchanged
	}
	values := make([]types.IDV7, 0, len(t.Labels)+len(in.AddLabels))
	if in.Labels != nil {
		replaced, err := refs.labelValues(ctx, "labels", *in.Labels)
		if err != nil {
			return nil, err
		}
		values = append(values, replaced...)
	} else {
		for _, l := range t.Labels {
			values = append(values, l.Value)
		}
	}
	added, err := refs.labelValues(ctx, "add_labels", in.AddLabels)
	if err != nil {
		return nil, err
	}
	for _, v := range added {
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	removed, err := refs.labelValues(ctx, "remove_labels", in.RemoveLabels)
	if err != nil {
		return nil, err
	}
	values = slices.DeleteFunc(values, func(v types.IDV7) bool { return slices.Contains(removed, v) })
	return &values, nil
}

// assignee checks an assignee is a member of the project; nil when none.
func (h *Handler) assignee(ctx context.Context, p projects.Project, raw string) (*types.IDV7, error) {
	id, err := parseOptionalID("assignee", raw)
	if err != nil || id == nil {
		return id, err
	}
	member, err := p.IsMember(ctx, *id)
	if err != nil {
		return nil, fmt.Errorf("failed to check the assignee: %w", err)
	}
	if !member {
		return nil, Invalid("the assignee must be a member of the project")
	}
	return id, nil
}

// createDescription creates the description document of a new task, from
// Markdown, in tx.
func (h *Handler) createDescription(
	ctx context.Context,
	c *Caller,
	project types.IDV7,
	profile documents.Profile,
	markdown string,
	tx pgx.Tx,
) (types.IDV7, error) {
	blocks, err := h.markdownBlocks(ctx, c, markdown)
	if err != nil {
		return types.IDV7{}, err
	}
	d, err := h.documents.CreateDescription(ctx, project, profile, new(c.User.ID()), tx)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to create the description: %w", err)
	}
	if len(blocks) == 0 {
		return d.ID, nil
	}
	if _, err = h.documents.CreateVersion(ctx, documents.CreateVersionParams{
		Document: d.ID, Blocks: blocks, Actor: new(c.User.ID()),
	}, tx); err != nil {
		return types.IDV7{}, documentError(err)
	}
	return d.ID, nil
}

// saveDescription replaces the description of a task, creating its
// document if it has none yet.
func (h *Handler) saveDescription(
	ctx context.Context,
	c *Caller,
	project types.IDV7,
	t projects.Task,
	markdown string,
	params *projects.UpdateTaskParams,
	tx pgx.Tx,
) error {
	doc, err := h.replaceDescription(
		ctx, c, project, documents.ProfileTaskDescription, t.DescriptionDocument, markdown, tx,
	)
	if err != nil {
		return err
	}
	if doc.Valid {
		params.DescriptionDocument = &doc.IDV7
	}
	return nil
}

// replaceDescription replaces a description with Markdown: a new version
// of its document, or a new document of the profile when there is none
// (and the Markdown is not empty), which it returns.
func (h *Handler) replaceDescription(
	ctx context.Context,
	c *Caller,
	project types.IDV7,
	profile documents.Profile,
	current types.NullIDV7,
	markdown string,
	tx pgx.Tx,
) (types.NullIDV7, error) {
	if !current.Valid {
		if strings.TrimSpace(markdown) == "" {
			return types.NullIDV7{}, nil
		}
		doc, err := h.createDescription(ctx, c, project, profile, markdown, tx)
		if err != nil {
			return types.NullIDV7{}, err
		}
		return types.NewNullIDV7FromIDV7(&doc), nil
	}
	blocks, err := h.markdownBlocks(ctx, c, markdown)
	if err != nil {
		return types.NullIDV7{}, err
	}
	if _, err = h.documents.CreateVersion(ctx, documents.CreateVersionParams{
		Document: current.IDV7, Blocks: blocks, Actor: new(c.User.ID()),
	}, tx); err != nil {
		return types.NullIDV7{}, documentError(err)
	}
	return types.NullIDV7{}, nil
}

// changes tells whether an update changes a field of the task itself: an
// empty one would still bump its update time.
func changes(p projects.UpdateTaskParams) bool {
	return p.Name != nil || p.DescriptionDocument != nil || p.Status.Set || p.Assignee.Set || p.DueDate.Set ||
		p.Milestone.Set || p.Sprint.Set || p.Labels != nil
}

// listTasksParams converts what list_tasks was given.
func (h *Handler) listTasksParams(
	ctx context.Context,
	c *Caller,
	refs *taskRefs,
	in ListTasksInput,
) (projects.ListTasksParams, error) {
	params := projects.ListTasksParams{
		Project:       refs.p.ID(),
		Completed:     in.Completed,
		CompletedOnly: in.CompletedOnly,
		ExcludeClosed: in.ExcludeClosed,
		Archived:      in.Archived,
		ArchivedOnly:  in.ArchivedOnly,
		WithSubTasks:  in.WithSubTasks,
		TopLevelOnly:  in.TopLevelOnly,
		OrderDesc:     in.Desc,
	}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	if q := strings.TrimSpace(in.Query); q != "" {
		params.Name = &q
	}
	err := planningFilters(ctx, refs, in, &params)
	if err != nil {
		return params, err
	}
	if params.Assignee, err = parseIDs("assignees", in.Assignees); err != nil {
		return params, err
	}
	if in.Unassigned {
		params.Assigned = new(false)
	}
	if params.ParentTask, err = h.optionalTaskID(ctx, c, "parent", in.Parent); err != nil {
		return params, err
	}
	if params.DueAfter, err = parseOptionalTime("due_after", in.DueAfter); err != nil {
		return params, err
	}
	if params.DueBefore, err = parseOptionalTime("due_before", in.DueBefore); err != nil {
		return params, err
	}
	switch order := projects.ListTasksOrder(strings.TrimSpace(in.Order)); order {
	case "":
		// A parent's sub-tasks come in their manual order, as get_task's
		// children do.
		if params.ParentTask != nil {
			params.Order = projects.OrderTasksPosition
		}
	case projects.OrderTasksCreated, projects.OrderTasksName, projects.OrderTasksAssignee,
		projects.OrderTasksDueDate, projects.OrderTasksDoneAt, projects.OrderTasksPosition:
		params.Order = order
	default:
		return params, Invalid("order is one of created, name, assignee, due_date, done_at or position: %q", in.Order)
	}
	return params, nil
}

// planningFilters converts the status, label, milestone and sprint
// filters of list_tasks.
func planningFilters(ctx context.Context, refs *taskRefs, in ListTasksInput, params *projects.ListTasksParams) error {
	for _, s := range in.Statuses {
		id, err := refs.status(ctx, "statuses", s)
		if err != nil {
			return err
		}
		if id == nil {
			params.WithStatus = new(false)
			continue
		}
		params.Status = append(params.Status, *id)
	}
	if strings.TrimSpace(in.Labels) != "" {
		var err error
		if params.Labels, err = refs.labelFilter(ctx, in.Labels); err != nil {
			return err
		}
	}
	for _, m := range in.Milestones {
		if strings.EqualFold(strings.TrimSpace(m), noneFilter) {
			params.WithMilestone = new(false)
			continue
		}
		id, err := refs.milestone(ctx, "milestones", m)
		if err != nil {
			return err
		}
		params.Milestone = append(params.Milestone, id)
	}
	for _, s := range in.Sprints {
		if strings.EqualFold(strings.TrimSpace(s), noneFilter) {
			params.WithSprint = new(false)
			continue
		}
		n, err := refs.sprint("sprints", s)
		if err != nil {
			return err
		}
		params.Sprint = append(params.Sprint, n)
	}
	return nil
}

// projectOut writes a project.
// projectOut writes a project; `groups` names its group as the caller
// sees it ([projects.Instance.GroupRefs]).
func projectOut(p projects.Project, groups map[types.IDV7]projects.GroupRef) Project {
	out := Project{
		ID:                p.ID().String(),
		Name:              p.Name(),
		Slug:              p.Slug(),
		Description:       p.Description(),
		Private:           p.Private(),
		ArchivedAt:        p.ArchivedAt(),
		OpenTasks:         p.OpenedTasksCount(),
		Members:           p.MemberCount(),
		StatusesFromGroup: p.StatusesFromGroup(),
	}
	if id := p.Group(); id != nil {
		out.Group = &ProjectGroupRef{ID: id.String()}
		if g, ok := groups[*id]; ok {
			out.Group.Name, out.Group.Visible = g.Name, g.Visible
		}
	}
	return out
}

// taskOut writes a task, without its description.
func taskOut(ctx context.Context, t projects.Task, refs *taskRefs, people *people) Task {
	return Task{
		ID:            t.ID.String(),
		Number:        "#" + strconv.FormatInt(t.Number, 10),
		Project:       t.Project.String(),
		Parent:        nullID(t.ParentTask),
		Name:          t.Name,
		Status:        refs.statusOut(ctx, t.Status),
		Assignee:      people.refNull(ctx, t.Assignee),
		DueDate:       t.DueDate,
		Labels:        refs.labelsOut(ctx, t.Labels),
		Milestone:     refs.milestoneOut(ctx, t.Milestone),
		Sprint:        t.Sprint,
		CompletedAt:   t.CompletedAt,
		Closed:        t.Closed,
		ArchivedAt:    t.ArchivedAt,
		SubTasks:      t.SubTasksCount,
		SubTasksDone:  t.SubTasksDoneCount,
		CreatedBy:     people.refNull(ctx, t.CreatedBy),
		CreatedAt:     t.CreatedAt,
		UpdatedAt:     t.UpdatedAt,
		CreatedViaApp: appName(t.CreatedViaApp),
		UpdatedViaApp: appName(t.UpdatedViaApp),
	}
}

// taskRefOut names a task.
func taskRefOut(ctx context.Context, t projects.Task, refs *taskRefs) TaskRef {
	return TaskRef{
		ID:        t.ID.String(),
		Number:    "#" + strconv.FormatInt(t.Number, 10),
		Name:      t.Name,
		Status:    refs.statusOut(ctx, t.Status).Name,
		Completed: t.CompletedAt != nil,
		Closed:    t.Closed,
	}
}

// projectTarget is a project, for the call history.
func projectTarget(p projects.Project) *oauth.Target {
	return &oauth.Target{Type: "project", ID: p.ID().String(), Label: p.Name()}
}

// taskTarget is a task, for the call history.
func taskTarget(t projects.Task) *oauth.Target {
	return &oauth.Target{Type: "task", ID: t.ID.String(), Label: fmt.Sprintf("#%d %s", t.Number, t.Name)}
}

// projectError tells the app why a project or task call failed, or keeps
// an unexpected error to log.
func projectError(err error) error {
	switch {
	case errors.Is(err, projects.ErrNoSuchProject):
		return Invalid("no such project, or the user cannot see it")
	case errors.Is(err, projects.ErrNoSuchTask):
		return Invalid("no such task, or the user cannot see it")
	case errors.Is(err, projects.ErrNoSuchTaskStatus):
		return Invalid("no such status in this project: see list_task_statuses")
	case errors.Is(err, projects.ErrNotProjectMember):
		return Denied("only members of the project can change it")
	case errors.Is(err, projects.ErrNotProjectAdmin):
		return Denied("only admins of the project or of the workspace can do this")
	case errors.Is(err, projects.ErrProjectArchived):
		return Denied("the project is archived: it is read-only")
	case errors.As(err, new(*projects.InheritedError)):
		return inheritedError(err)
	case errors.Is(err, projects.ErrInvalidTaskName):
		return Invalid("the task's name is required, 256 characters at most")
	case errors.Is(err, projects.ErrSubTaskNesting):
		return Invalid("a sub-task cannot have sub-tasks")
	case errors.Is(err, projects.ErrNestedWithParent):
		return Invalid("sub_tasks nested cannot be combined with parent")
	case errors.Is(err, projects.ErrParentTaskMismatch):
		return Invalid("the parent task is in another project")
	case errors.Is(err, projects.ErrInvalidTaskAnchor):
		return Invalid("after must be a task of the same column (or, for a sub-task, a sibling)")
	case errors.Is(err, projects.ErrTaskHasSubTasks):
		return Invalid("a task with sub-tasks cannot become a sub-task")
	case errors.Is(err, projects.ErrTaskOwnParent):
		return Invalid("a task cannot be its own parent")
	case errors.Is(err, projects.ErrParentArchived):
		return Invalid("the parent task is archived")
	default:
		return planningError(err)
	}
}

// planningError converts the errors of milestones and sprints, then the
// others ([labelError]).
func planningError(err error) error {
	switch {
	case errors.Is(err, projects.ErrMilestonesDisabled):
		return Invalid("milestones are disabled for this project: an admin turns them on with update_project")
	case errors.Is(err, projects.ErrNoSuchMilestone):
		return Invalid("no such milestone in this project: see list_milestones")
	case errors.Is(err, projects.ErrInvalidMilestoneName):
		return Invalid("the milestone's name is required, %d characters at most", projects.MaxMilestoneNameLength)
	case errors.Is(err, projects.ErrUsedMilestoneName):
		return Invalid("another milestone of the project already has this name")
	case errors.Is(err, projects.ErrMilestoneOnSubTask):
		return Invalid("only top-level tasks belong to a milestone, not sub-tasks")
	case errors.Is(err, projects.ErrSprintsDisabled):
		return Invalid("sprints are disabled for this project: an admin turns them on with update_sprint_settings")
	case errors.Is(err, projects.ErrClosedSprint):
		return Invalid("this sprint is closed: plan the task in the current sprint or a later one")
	case errors.Is(err, projects.ErrSprintAlreadyClosed):
		return Invalid("the current sprint was closed meanwhile: see list_sprints")
	case errors.Is(err, projects.ErrInvalidSprint):
		return Invalid("no such sprint: see list_sprints")
	case errors.Is(err, projects.ErrSprintOnSubTask):
		return Invalid("only top-level tasks are planned in a sprint, not sub-tasks")
	default:
		return labelError(err)
	}
}
