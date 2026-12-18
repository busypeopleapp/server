package messages

import "busypeople.tech/server/pkg/types"

// ProjectGrantAdmin represents a message sent when a user has been granted
// admin privileges on a project.
type ProjectGrantAdmin struct {
	ProjectID types.IDV7 `json:"project_id"`
	UserID    types.IDV7 `json:"user_id"`
}

// NewProjectGrantAdmin creates a new ProjectGrantAdmin message.
func NewProjectGrantAdmin(project, user types.IDV7) Message {
	return &ProjectGrantAdmin{
		ProjectID: project,
		UserID:    user,
	}
}

// GetType returns the type of the message.
func (m *ProjectGrantAdmin) GetType() Type {
	return TypeProjectGrantAdmin
}
