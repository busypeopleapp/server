package messages

import "busypeople.tech/server/pkg/types"

// ProjectCreated represents a message sent when a project is created.
type ProjectCreated struct {
	ProjectID   types.IDV7 `json:"project_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewProjectCreated creates a new ProjectCreated message.
func NewProjectCreated(project, workspace types.IDV7) Message {
	return &ProjectCreated{
		ProjectID:   project,
		WorkspaceID: workspace,
	}
}

// GetType returns the type of the message.
func (m *ProjectCreated) GetType() Type {
	return TypeProjectCreated
}
