package messages

import "busypeople.tech/server/pkg/types"

// ProjectRevokeAdmin represents a message sent when admin privileges have
// been revoked from a project member.
type ProjectRevokeAdmin struct {
	ProjectID types.IDV7 `json:"project_id"`
	UserID    types.IDV7 `json:"user_id"`
}

// NewProjectRevokeAdmin creates a new ProjectRevokeAdmin message.
func NewProjectRevokeAdmin(project, user types.IDV7) Message {
	return &ProjectRevokeAdmin{
		ProjectID: project,
		UserID:    user,
	}
}

// GetType returns the type of the message.
func (m *ProjectRevokeAdmin) GetType() Type {
	return TypeProjectRevokeAdmin
}
