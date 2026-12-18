package messages

import "busypeople.tech/server/pkg/types"

// ProjectUpdated represents a message sent when a project is updated.
type ProjectUpdated struct {
	ProjectID   types.IDV7 `json:"project_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewProjectUpdated creates a new ProjectUpdated message.
func NewProjectUpdated(project, workspace types.IDV7) Message {
	return &ProjectUpdated{
		ProjectID:   project,
		WorkspaceID: workspace,
	}
}

// GetType returns the type of the message.
func (m *ProjectUpdated) GetType() Type {
	return TypeProjectUpdated
}
