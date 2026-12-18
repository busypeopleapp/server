package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceStateChanged is published on the chat channel, routed by
// workspace, when an instance admin sets a workspace's state, for the
// workspace's sockets.
type WorkspaceStateChanged struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	// State is active, read_only or locked.
	State string `json:"state"`
}

// GetType returns the type of the message.
func (m *WorkspaceStateChanged) GetType() Type {
	return TypeWorkspaceStateChanged
}
