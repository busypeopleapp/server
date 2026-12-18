package messages

import "busypeople.tech/server/pkg/types"

// RealtimeDisconnect is published on the chat channel, routed by
// workspace, to close a user's realtime sockets on every instance (the
// user was removed from the workspace), or every socket of the workspace
// when WholeWorkspace is set (it was deleted; UserID is then empty).
// Clients reconnect with a fresh view of their workspaces.
type RealtimeDisconnect struct {
	WorkspaceID    types.IDV7 `json:"workspace_id"`
	UserID         types.IDV7 `json:"user_id,omitzero"`
	WholeWorkspace bool       `json:"whole_workspace,omitempty"`
}

// NewRealtimeDisconnect creates a RealtimeDisconnect message.
func NewRealtimeDisconnect(workspace, user types.IDV7) Message {
	return &RealtimeDisconnect{
		WorkspaceID: workspace,
		UserID:      user,
	}
}

// NewRealtimeDisconnectWorkspace creates a RealtimeDisconnect message
// closing every socket of a workspace.
func NewRealtimeDisconnectWorkspace(workspace types.IDV7) Message {
	return &RealtimeDisconnect{
		WorkspaceID:    workspace,
		WholeWorkspace: true,
	}
}

// GetType returns the type of the message.
func (m *RealtimeDisconnect) GetType() Type {
	return TypeRealtimeDisconnect
}
