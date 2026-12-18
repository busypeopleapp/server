package messages

import "busypeople.tech/server/pkg/types"

// TaskCompleted represents a message sent when a task is done or no longer
// done: completed or reopened, and closed or a closed task reopened.
// `Completed` says whether the task is now done, `Closed` whether the
// transition is a closing (or the reopening of a closed task) rather than
// a completion.
type TaskCompleted struct {
	TaskID    types.IDV7 `json:"task_id"`
	ProjectID types.IDV7 `json:"project_id"`
	Completed bool       `json:"completed"`
	Closed    bool       `json:"closed,omitempty"`
}

// NewTaskCompleted creates a new TaskCompleted message.
func NewTaskCompleted(task, project types.IDV7, completed bool) Message {
	return &TaskCompleted{TaskID: task, ProjectID: project, Completed: completed}
}

// NewTaskClosed creates a new TaskCompleted message for a task closed
// (`closed`) or a closed task reopened.
func NewTaskClosed(task, project types.IDV7, closed bool) Message {
	return &TaskCompleted{TaskID: task, ProjectID: project, Completed: closed, Closed: true}
}

// GetType returns the type of the message.
func (m *TaskCompleted) GetType() Type {
	return TypeTaskCompleted
}
