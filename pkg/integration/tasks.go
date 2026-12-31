package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// TaskOrder is how [Client.ListTasks] sorts.
type TaskOrder string

// The orders.
const (
	// TaskOrderCreated is the default: the newest first.
	TaskOrderCreated TaskOrder = "created"
	TaskOrderName    TaskOrder = "name"
	// TaskOrderAssignee sorts by the assignee's name.
	TaskOrderAssignee TaskOrder = "assignee"
	TaskOrderDueDate  TaskOrder = "due_date"
	// TaskOrderDone has the last ones done first.
	TaskOrderDone TaskOrder = "done_at"
	// TaskOrderPosition is the manual order: filter on one status or one
	// parent.
	TaskOrderPosition TaskOrder = "position"
)

// The fields both written and filtered on.
const (
	fieldCompleted = "completed"
	fieldArchived  = "archived"
)

// NewTask is a task to create.
type NewTask struct {
	// Name is required, 256 characters at most.
	Name string `json:"name"`
	// Description is in Markdown, 1 MiB at most.
	Description string `json:"description_markdown,omitempty"`
	// ParentTask makes it a sub-task of this task, that has no parent
	// itself.
	ParentTask string `json:"parent_task,omitempty"`
	// Assignee is a member's user id.
	Assignee string `json:"assignee,omitempty"`
	// Status is one of the project's ([Client.ListTaskStatuses]); to do when
	// empty. One that completes tasks completes it.
	Status  string     `json:"status,omitempty"`
	DueDate *time.Time `json:"due_date,omitempty"`
	// Milestone is one of the project's ([Client.ListMilestones]), and
	// Sprint the number of one not closed: neither for a sub-task.
	Milestone string `json:"milestone,omitempty"`
	Sprint    *int32 `json:"sprint,omitempty"`
	// Labels are written category::value, or are ids of values, 50 at most
	// ([Client.ListTaskLabels]).
	Labels []string `json:"labels,omitempty"`
}

// TaskEdit is what [Client.UpdateTask] changes: what is nil stays as it is.
type TaskEdit struct {
	// Name is the new name; empty keeps it.
	Name string
	// Assignee, Status and Milestone are new ids; an empty one unassigns
	// the task, puts it back to do or takes it out of its milestone. A
	// status that completes tasks completes it, and leaving one reopens it.
	Assignee  *string
	Status    *string
	Milestone *string
	// Sprint is the number of the new sprint; 0 takes the task out of its
	// sprint.
	Sprint *int32
	// DueDate is the new date; a zero time removes it.
	DueDate *time.Time
	// Labels replace the task's, as in [NewTask]; an empty slice removes
	// them.
	Labels []string
}

// TaskMove is where [Client.MoveTask] puts a task.
type TaskMove struct {
	// ParentTask is the task to put it under; an empty id makes it a task of
	// its own, nil keeps its parent.
	ParentTask *string
	// Status is the column to put it in; an empty id is to do, nil keeps it.
	Status *string
	// After is the task it follows there; the first place when empty.
	After string
	// Reopen also reopens it when it is done.
	Reopen bool
}

// TasksQuery filters, sorts and pages [Client.ListTasks]. The filters add up;
// the ids of one are alternatives.
type TasksQuery struct {
	// Text is a part of the name, or a number (123 or #123).
	Text string
	// ParentTask lists the sub-tasks of a task; TopLevelOnly leaves all
	// sub-tasks out.
	ParentTask   string
	TopLevelOnly bool
	Assignees    []string
	// Assigned set to false lists the tasks of nobody, besides those of
	// Assignees; set to true, those of anyone.
	Assigned *bool
	Statuses []string
	// WithStatus set to false lists the tasks to do, which have no status,
	// besides those of Statuses.
	WithStatus *bool
	Milestones []string
	// Sprints are numbers, or current.
	Sprints []string
	// Labels is an expression, such as
	// priority::high and not area::[api, web].
	Labels string
	// DueAfter and DueBefore are included; zero for no bound.
	DueAfter  time.Time
	DueBefore time.Time
	// Completed and Archived add the tasks done (closed ones too) and the
	// archived ones, left out otherwise.
	Completed bool
	Archived  bool
	// Order is [TaskOrderCreated] when empty; Reverse turns it around.
	Order   TaskOrder
	Reverse bool
	// Offset and Limit page the list: Limit tasks, 100 at most, from
	// Offset; the server's default page, 20, when Limit is 0.
	Offset, Limit int
}

// Project is a project. Only the fields an integration needs most are typed.
type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	// Private tells only its members see it.
	Private           bool `json:"private"`
	MilestonesEnabled bool `json:"milestones_enabled"`
	SprintsEnabled    bool `json:"sprints_enabled"`
	// CurrentSprint is the number of the sprint going on.
	CurrentSprint int32 `json:"current_sprint"`
	// ArchivedAt is set on an archived project, which is read-only.
	ArchivedAt *time.Time `json:"archived_at"`
}

// TaskStatus is a status a task may have, besides to do, which is none.
type TaskStatus struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
	// Completes tells it completes the tasks that reach it.
	Completes bool `json:"completes"`
}

// Milestone is a milestone of a project.
type Milestone struct {
	ID          string     `json:"id"`
	Project     string     `json:"project"`
	Name        string     `json:"name"`
	DueDate     *time.Time `json:"due_date,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// LabelCategory is a category of labels.
type LabelCategory struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Color is #rrggbb.
	Color string `json:"color"`
	// Multiple tells an item may have several of its values.
	Multiple bool `json:"multiple"`
	// Values are given by [Client.ListTaskLabels] only.
	Values []LabelValue `json:"values,omitempty"`
}

// LabelValue is a value of a category.
type LabelValue struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color"`
}

// Label is a label of a task: a value, and its category.
type Label struct {
	// ID is the value's.
	ID       string        `json:"id"`
	Category LabelCategory `json:"category"`
	Value    LabelValue    `json:"value"`
}

// String is the label as [NewTask] and [TaskEdit] take it: category::value.
func (l Label) String() string {
	return l.Category.Name + "::" + l.Value.Name
}

// MarshalJSON writes what changes only, and null for what is removed.
func (e TaskEdit) MarshalJSON() ([]byte, error) {
	out := map[string]any{}
	if e.Name != "" {
		out["name"] = e.Name
	}
	setID(out, "assignee", e.Assignee)
	setID(out, "status", e.Status)
	setID(out, "milestone", e.Milestone)
	if e.Sprint != nil {
		out["sprint"] = e.Sprint
		if *e.Sprint == 0 {
			out["sprint"] = nil
		}
	}
	if e.DueDate != nil {
		out["due_date"] = e.DueDate
		if e.DueDate.IsZero() {
			out["due_date"] = nil
		}
	}
	if e.Labels != nil {
		out["labels"] = e.Labels
	}
	return json.Marshal(out) //nolint:wrapcheck // the encoder's error, as is
}

// MarshalJSON writes what changes only, and null for what is removed.
func (m TaskMove) MarshalJSON() ([]byte, error) {
	out := map[string]any{}
	setID(out, "parent_task", m.ParentTask)
	setID(out, "status", m.Status)
	if m.After != "" {
		out["after"] = m.After
	}
	if m.Reopen {
		out["reopen"] = true
	}
	return json.Marshal(out) //nolint:wrapcheck // the encoder's error, as is
}

// CreateTask creates a task in a project the bot is a member of
// (tasks:write). Calling it again creates another one: after an error that is
// not an [*APIError], such as a timeout, the task may exist.
func (c *Client) CreateTask(ctx context.Context, project string, t NewTask) (*Task, error) {
	out := &Task{}
	if err := c.Do(ctx, http.MethodPost, projectPath(project)+"/tasks", t, out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateTask changes a task (tasks:write), but its description, a document of
// its own: write it with [Client.SavePage] on [Task.DescriptionDocument]
// (pages:write).
func (c *Client) UpdateTask(ctx context.Context, project, task string, e TaskEdit) (*Task, error) {
	return c.changeTask(ctx, http.MethodPatch, taskPath(project, task), e)
}

// CompleteTask completes a task (tasks:write), and its open sub-tasks too
// with withSubTasks. It keeps its status.
func (c *Client) CompleteTask(ctx context.Context, project, task string, withSubTasks bool) (*Task, error) {
	return c.changeTask(ctx, http.MethodPut, taskPath(project, task)+"/completed",
		map[string]bool{fieldCompleted: true, "with_sub_tasks": withSubTasks})
}

// CloseTask closes a task (tasks:write): done without being completed, as
// one that will not be made. Its open sub-tasks are too with withSubTasks.
func (c *Client) CloseTask(ctx context.Context, project, task string, withSubTasks bool) (*Task, error) {
	return c.changeTask(ctx, http.MethodPut, taskPath(project, task)+"/closed",
		map[string]bool{"closed": true, "with_sub_tasks": withSubTasks})
}

// ReopenTask reopens a task completed or closed (tasks:write).
func (c *Client) ReopenTask(ctx context.Context, project, task string) (*Task, error) {
	return c.changeTask(ctx, http.MethodPut, taskPath(project, task)+"/completed",
		map[string]bool{fieldCompleted: false})
}

// ArchiveTask archives a task and its sub-tasks (tasks:write). Integrations
// cannot delete tasks.
func (c *Client) ArchiveTask(ctx context.Context, project, task string) (*Task, error) {
	return c.changeTask(ctx, http.MethodPut, taskPath(project, task)+"/archived", map[string]bool{fieldArchived: true})
}

// UnarchiveTask brings an archived task back, with the sub-tasks archived
// with it (tasks:write).
func (c *Client) UnarchiveTask(ctx context.Context, project, task string) (*Task, error) {
	return c.changeTask(ctx, http.MethodPut, taskPath(project, task)+"/archived", map[string]bool{fieldArchived: false})
}

// MoveTask places a task in the manual order (tasks:write), in another status
// or under another task when given. Under a task, it leaves its milestone and
// its sprint.
func (c *Client) MoveTask(ctx context.Context, project, task string, m TaskMove) (*Task, error) {
	return c.changeTask(ctx, http.MethodPut, taskPath(project, task)+"/position", m)
}

// GetTaskByNumber reads a task by its number, the 123 of #123, unique in the
// workspace (tasks:read).
func (c *Client) GetTaskByNumber(ctx context.Context, number int64) (*Task, error) {
	out := &Task{}
	path := "/projects/tasks/by_number/" + strconv.FormatInt(number, 10)
	if err := c.Do(ctx, http.MethodGet, path, nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListTasks lists the tasks of a project (tasks:read), without those done or
// archived unless asked.
func (c *Client) ListTasks(ctx context.Context, project string, query TasksQuery) ([]Task, error) {
	path := projectPath(project) + "/tasks"
	if q := query.values(); len(q) > 0 {
		path += "?" + q.Encode()
	}
	return readList[Task](ctx, c, path, itemsRange(query.Offset, query.Limit))
}

// ListProjects lists the projects the bot is a member of (tasks:read), the
// most recently active first.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	return readList[Project](ctx, c, "/projects/my", nil)
}

// ListTaskStatuses lists the statuses of a project's tasks, in order
// (tasks:read).
func (c *Client) ListTaskStatuses(ctx context.Context, project string) ([]TaskStatus, error) {
	return readList[TaskStatus](ctx, c, projectPath(project)+"/task-statuses", nil)
}

// ListTaskLabels lists the labels a project's tasks may have, by category
// (tasks:read).
func (c *Client) ListTaskLabels(ctx context.Context, project string) ([]LabelCategory, error) {
	return readList[LabelCategory](ctx, c, projectPath(project)+"/labels", nil)
}

// ListMilestones lists the milestones of a project, the open ones first
// (tasks:read).
func (c *Client) ListMilestones(ctx context.Context, project string) ([]Milestone, error) {
	return readList[Milestone](ctx, c, projectPath(project)+"/milestones", nil)
}

// changeTask makes a call that answers the task changed.
func (c *Client) changeTask(ctx context.Context, method, path string, in any) (*Task, error) {
	out := &Task{}
	if err := c.Do(ctx, method, path, in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// values is the query string.
func (q TasksQuery) values() url.Values {
	out := url.Values{}
	for name, v := range map[string]string{
		"name": q.Text, "parent_task": q.ParentTask, "labels": q.Labels, "order": string(q.Order),
	} {
		if v != "" {
			out.Set(name, v)
		}
	}
	for name, ids := range map[string][]string{
		"assignee": q.Assignees, "status": q.Statuses, "milestone": q.Milestones, "sprint": q.Sprints,
	} {
		if len(ids) > 0 {
			out[name] = ids
		}
	}
	for name, on := range map[string]bool{
		"top_level_only": q.TopLevelOnly, fieldCompleted: q.Completed, fieldArchived: q.Archived, "order_desc": q.Reverse,
	} {
		if on {
			out.Set(name, "true")
		}
	}
	for name, b := range map[string]*bool{"assigned": q.Assigned, "with_status": q.WithStatus} {
		if b != nil {
			out.Set(name, strconv.FormatBool(*b))
		}
	}
	for name, at := range map[string]time.Time{"due_after": q.DueAfter, "due_before": q.DueBefore} {
		if !at.IsZero() {
			out.Set(name, at.Format(time.RFC3339Nano))
		}
	}
	return out
}

// readList reads a list. It is no method: they take no type parameters.
func readList[T any](ctx context.Context, c *Client, path string, header http.Header) ([]T, error) {
	var out struct {
		List []T `json:"list"`
	}
	if err := c.do(ctx, http.MethodGet, path, header, nil, &out); err != nil {
		return nil, err
	}
	return out.List, nil
}

// itemsRange asks for limit items from offset; the server's default page
// when limit is 0.
func itemsRange(offset, limit int) http.Header {
	if limit <= 0 {
		return nil
	}
	return http.Header{"Range": {"items=" + strconv.Itoa(offset) + "-" + strconv.Itoa(offset+limit-1)}}
}

// setID sets an id that changes: null when it is empty.
func setID(out map[string]any, name string, id *string) {
	switch {
	case id == nil:
	case *id == "":
		out[name] = nil
	default:
		out[name] = *id
	}
}

func projectPath(project string) string {
	return "/projects/" + url.PathEscape(project)
}

func taskPath(project, task string) string {
	return projectPath(project) + "/tasks/" + url.PathEscape(task)
}
