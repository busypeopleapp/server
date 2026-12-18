package messages

import "busypeople.tech/server/pkg/types"

// TaskUpdated represents a message sent when a task is updated. Carries
// just the identity — consumers re-fetch the row when needed.
type TaskUpdated struct {
	TaskID    types.IDV7 `json:"task_id"`
	ProjectID types.IDV7 `json:"project_id"`
}

// NewTaskUpdated creates a new TaskUpdated message.
func NewTaskUpdated(task, project types.IDV7) Message {
	return &TaskUpdated{TaskID: task, ProjectID: project}
}

// GetType returns the type of the message.
func (m *TaskUpdated) GetType() Type {
	return TypeTaskUpdated
}
