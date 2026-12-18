package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceMemberErased is published on the chat channel, routed by
// workspace, once a former member's data was erased from the workspace,
// for the workspace's sockets.
type WorkspaceMemberErased struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
}

// GetType returns the type of the message.
func (m *WorkspaceMemberErased) GetType() Type {
	return TypeWorkspaceMemberErased
}
