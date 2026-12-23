package statusesrest

import "busypeople.tech/server/pkg/types"

// StatusBody is the body creating a task status, shared by the projects
// and project groups resources.
//
// `FromTodo` flags whether tasks with no status (the implicit "todo"
// state) may transition into this one. `AfterStatuses` lists the status
// ids that may transition INTO this one. At least one of (`FromTodo ==
// true`, non-empty `AfterStatuses`) must hold — otherwise the status is
// unreachable and the create is rejected. `VisualEditorX` /
// `VisualEditorY` are the optional 2D canvas coordinates used by the
// visual flow editor. `Completes` makes the status complete the tasks that
// reach it.
type StatusBody struct {
	Name          string       `json:"name"                      description:"Status name (must be unique within the project, or the group)"                                                    validate:"required,max=64"`
	Color         string       `json:"color,omitempty"           description:"Optional UI color (free-form string, e.g. hex)"                                                                   validate:"max=32"`
	FromTodo      bool         `json:"from_todo,omitempty"       description:"True when a task with no status may transition into this status"`
	AfterStatuses []types.IDV7 `json:"after_statuses,omitempty"  description:"Status ids that may transition INTO this one"`
	VisualEditorX *float64     `json:"visual_editor_x,omitempty" description:"Optional X coordinate of the status node in the visual editor"`
	VisualEditorY *float64     `json:"visual_editor_y,omitempty" description:"Optional Y coordinate of the status node in the visual editor"`
	Completes     bool         `json:"completes,omitempty"       description:"True to complete the tasks that reach this status, and reopen those that leave it for one that does not complete"`
}

// StatusPatchBody is the body updating a task status: omitted fields are
// left unchanged. For `AfterStatuses`, an empty array clears the list.
type StatusPatchBody struct {
	Name          *string       `json:"name,omitempty"            description:"New status name"                                                                                                                                      validate:"omitempty,max=64"`
	Color         *string       `json:"color,omitempty"           description:"New status color (empty string = no color)"                                                                                                           validate:"omitempty,max=32"`
	FromTodo      *bool         `json:"from_todo,omitempty"       description:"New from_todo flag"`
	AfterStatuses *[]types.IDV7 `json:"after_statuses,omitempty"  description:"New after_statuses list"`
	VisualEditorX *float64      `json:"visual_editor_x,omitempty" description:"New X coordinate of the status node in the visual editor"`
	VisualEditorY *float64      `json:"visual_editor_y,omitempty" description:"New Y coordinate of the status node in the visual editor"`
	Completes     *bool         `json:"completes,omitempty"       description:"Whether the status completes the tasks that reach it. The tasks already in it stay as they are: turning it on returns how many are open (open_tasks)"`
}
