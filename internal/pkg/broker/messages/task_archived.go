package messages

import "busypeople.tech/server/pkg/types"

// TaskArchived represents a message sent when a task is archived or
// unarchived. `Archived` distinguishes the two transitions.
type TaskArchived struct {
	TaskID    types.IDV7 `json:"task_id"`
	ProjectID types.IDV7 `json:"project_id"`
	Archived  bool       `json:"archived"`
}

// NewTaskArchived creates a new TaskArchived message.
func NewTaskArchived(task, project types.IDV7, archived bool) Message {
	return &TaskArchived{TaskID: task, ProjectID: project, Archived: archived}
}

// GetType returns the type of the message.
func (m *TaskArchived) GetType() Type {
	return TypeTaskArchived
}
