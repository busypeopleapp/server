package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceRemovedMember represents a message sent when a user has been remobved from a workspace.
type WorkspaceRemovedMember struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
}

// NewWorkspaceRemovedMember creates a new WorkspaceRemovedMember message.
func NewWorkspaceRemovedMember(workspace, user types.IDV7) Message {
	return &WorkspaceRemovedMember{
		WorkspaceID: workspace,
		UserID:      user,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceRemovedMember) GetType() Type {
	return TypeWorkspaceRemovedMember
}
