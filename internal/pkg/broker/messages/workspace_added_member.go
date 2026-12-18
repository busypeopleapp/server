package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceAddedMember represents a message sent when a user has been added on a workspace.
type WorkspaceAddedMember struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
}

// NewWorkspaceAddedMember creates a new WorkspaceAddedMember message.
func NewWorkspaceAddedMember(workspace, user types.IDV7) Message {
	return &WorkspaceAddedMember{
		WorkspaceID: workspace,
		UserID:      user,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceAddedMember) GetType() Type {
	return TypeWorkspaceAddedMember
}
