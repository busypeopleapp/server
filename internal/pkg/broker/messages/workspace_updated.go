package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceUpdated represents a message sent when a workspace is updated.
type WorkspaceUpdated struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewWorkspaceUpdated creates a new WorkspaceUpdated message.
func NewWorkspaceUpdated(id types.IDV7) Message {
	return &WorkspaceUpdated{
		WorkspaceID: id,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceUpdated) GetType() Type {
	return TypeWorkspaceUpdated
}
