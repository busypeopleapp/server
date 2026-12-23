package statusesrest

import (
	"time"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// Where a status comes from (TaskStatusOutput.Scope).
const (
	ScopeProject = "project"
	ScopeGroup   = "group"
)

// TaskStatusOutput is a task status in REST responses, a project's or a
// project group's.
//
// `Color` is exposed as `omitempty` — the underlying column is nullable
// but the domain layer flattens NULL to "". `FromTodo` and
// `AfterStatuses` describe the per-status transition flow: a status is
// reachable from a task with NULL status iff `FromTodo == true`, and from
// any status `s` iff `s ∈ AfterStatuses`. `VisualEditorX` /
// `VisualEditorY` carry the canvas coordinates set by the visual flow
// editor; an absent value means the editor falls back to its default
// placement.
type TaskStatusOutput struct {
	ID            types.IDV7     `json:"id"`
	Project       types.NullIDV7 `json:"project,omitzero"          description:"The project of a project's status; absent for a group's"`
	Group         types.NullIDV7 `json:"group,omitzero"            description:"The project group of a group's status; absent for a project's"`
	Scope         string         `json:"scope"                     description:"project for a project's own status, group for its group's, which the project inherits"                                                                  validate:"required,oneof=project group"`
	Name          string         `json:"name"`
	Color         string         `json:"color,omitempty"`
	FromTodo      bool           `json:"from_todo"                 description:"True when a task with no status (the implicit todo state) may transition into this one"`
	AfterStatuses []types.IDV7   `json:"after_statuses"            description:"Status ids that may transition INTO this one"`
	VisualEditorX *float64       `json:"visual_editor_x,omitempty" description:"X coordinate of the status node in the visual editor; absent when unset"`
	VisualEditorY *float64       `json:"visual_editor_y,omitempty" description:"Y coordinate of the status node in the visual editor; absent when unset"`
	Completes     bool           `json:"completes"                 description:"True when a task reaching this status is completed, and reopened when it leaves it for one that does not complete"`
	OpenTasks     *int64         `json:"open_tasks,omitempty"      description:"Only in the answer to a PATCH that turned completes on: how many tasks in this status are open, and stay so (in every project using it, for a group's)"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
}

// TaskStatusesOutput is a list of task statuses in their canonical
// order. Not paginated — typically <10 rows.
type TaskStatusesOutput struct {
	List []TaskStatusOutput `json:"list" description:"The statuses, ordered by position" validate:"required"`
}

// TaskStatus is the output of a task status.
func TaskStatus(s projects.TaskStatus) TaskStatusOutput {
	out := TaskStatusOutput{
		ID:            s.ID,
		Scope:         ScopeProject,
		Name:          s.Name,
		Color:         s.Color,
		FromTodo:      s.FromTodo,
		AfterStatuses: s.AfterStatuses,
		VisualEditorX: s.VisualEditorX,
		VisualEditorY: s.VisualEditorY,
		Completes:     s.Completes,
		OpenTasks:     s.OpenTasks,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
	}
	if out.AfterStatuses == nil {
		out.AfterStatuses = []types.IDV7{}
	}
	if s.Group.Valid {
		out.Group, out.Scope = s.Group, ScopeGroup
	} else {
		out.Project = types.NewNullIDV7FromIDV7(&s.Project)
	}
	return out
}

// TaskStatuses is the output of a list of task statuses.
func TaskStatuses(list []projects.TaskStatus) TaskStatusesOutput {
	out := TaskStatusesOutput{List: make([]TaskStatusOutput, len(list))}
	for i, s := range list {
		out.List[i] = TaskStatus(s)
	}
	return out
}
