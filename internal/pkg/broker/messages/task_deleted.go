package messages

import "busypeople.tech/server/pkg/types"

// TaskDeleted represents a message sent when a task is deleted.
type TaskDeleted struct {
	TaskID    types.IDV7 `json:"task_id"`
	ProjectID types.IDV7 `json:"project_id"`
}

// NewTaskDeleted creates a new TaskDeleted message.
func NewTaskDeleted(task, project types.IDV7) Message {
	return &TaskDeleted{TaskID: task, ProjectID: project}
}

// GetType returns the type of the message.
func (m *TaskDeleted) GetType() Type {
	return TypeTaskDeleted
}
