package messages

import "busypeople.tech/server/pkg/types"

// ProjectRemovedMember represents a message sent when a user has been removed from a project.
type ProjectRemovedMember struct {
	ProjectID types.IDV7 `json:"project_id"`
	UserID    types.IDV7 `json:"user_id"`
}

// NewProjectRemovedMember creates a new ProjectRemovedMember message.
func NewProjectRemovedMember(project, user types.IDV7) Message {
	return &ProjectRemovedMember{
		ProjectID: project,
		UserID:    user,
	}
}

// GetType returns the type of the message.
func (m *ProjectRemovedMember) GetType() Type {
	return TypeProjectRemovedMember
}
