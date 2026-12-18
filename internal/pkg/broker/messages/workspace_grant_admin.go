package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceGrantAdmin represents a message sent when a user has been granted
// admin privileges. When WorkspaceID.Valid is false, the grant targets the
// instance-level admin role rather than a specific workspace.
type WorkspaceGrantAdmin struct {
	WorkspaceID types.NullIDV7 `json:"workspace_id"`
	UserID      types.IDV7     `json:"user_id"`
}

// NewWorkspaceGrantAdmin creates a new WorkspaceGrantAdmin message. Pass an
// invalid NullIDV7 (zero value) to signal an instance-level admin grant.
func NewWorkspaceGrantAdmin(workspace types.NullIDV7, user types.IDV7) Message {
	return &WorkspaceGrantAdmin{
		WorkspaceID: workspace,
		UserID:      user,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceGrantAdmin) GetType() Type {
	return TypeWorkspaceGrantAdmin
}
