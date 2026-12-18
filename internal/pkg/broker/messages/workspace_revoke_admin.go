package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceRevokeAdmin represents a message sent when a user has been revoked
// admin privileges. When WorkspaceID.Valid is false, the revocation targets
// the instance-level admin role rather than a specific workspace.
type WorkspaceRevokeAdmin struct {
	WorkspaceID types.NullIDV7 `json:"workspace_id"`
	UserID      types.IDV7     `json:"user_id"`
}

// NewWorkspaceRevokeAdmin creates a new WorkspaceRevokeAdmin message. Pass an
// invalid NullIDV7 (zero value) to signal an instance-level admin revocation.
func NewWorkspaceRevokeAdmin(workspace types.NullIDV7, user types.IDV7) Message {
	return &WorkspaceRevokeAdmin{
		WorkspaceID: workspace,
		UserID:      user,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceRevokeAdmin) GetType() Type {
	return TypeWorkspaceRevokeAdmin
}
