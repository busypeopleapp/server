package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceDeleted represents a message sent when a workspace is deleted:
// it is hidden from its members at once and purged later.
type WorkspaceDeleted struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// NewWorkspaceDeleted creates a new WorkspaceDeleted message.
func NewWorkspaceDeleted(id types.IDV7) Message {
	return &WorkspaceDeleted{
		WorkspaceID: id,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceDeleted) GetType() Type {
	return TypeWorkspaceDeleted
}
