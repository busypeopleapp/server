package messages

import "busypeople.tech/server/pkg/types"

// ProjectDeleted represents a message sent when a project is deleted.
type ProjectDeleted struct {
	ProjectID   types.IDV7 `json:"project_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewProjectDeleted creates a new ProjectDeleted message.
func NewProjectDeleted(project, workspace types.IDV7) Message {
	return &ProjectDeleted{
		ProjectID:   project,
		WorkspaceID: workspace,
	}
}

// GetType returns the type of the message.
func (m *ProjectDeleted) GetType() Type {
	return TypeProjectDeleted
}
