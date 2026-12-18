package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceCreated represents a message sent when a workspace is created.
type WorkspaceCreated struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewWorkspaceCreated creates a new WorkspaceCreated message.
func NewWorkspaceCreated(id types.IDV7) Message {
	return &WorkspaceCreated{
		WorkspaceID: id,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceCreated) GetType() Type {
	return TypeWorkspaceCreated
}
