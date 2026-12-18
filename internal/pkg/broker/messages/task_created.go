package messages

import "busypeople.tech/server/pkg/types"

// TaskCreated represents a message sent when a task is created. Sub-
// tasks emit the same message — `ParentTaskID` is set when the new
// task is a sub-task and zero (invalid) otherwise.
type TaskCreated struct {
	TaskID       types.IDV7     `json:"task_id"`
	ProjectID    types.IDV7     `json:"project_id"`
	ParentTaskID types.NullIDV7 `json:"parent_task_id,omitzero"`
}

// NewTaskCreated creates a new TaskCreated message.
func NewTaskCreated(task, project types.IDV7, parent types.NullIDV7) Message {
	return &TaskCreated{
		TaskID:       task,
		ProjectID:    project,
		ParentTaskID: parent,
	}
}

// GetType returns the type of the message.
func (m *TaskCreated) GetType() Type {
	return TypeTaskCreated
}
