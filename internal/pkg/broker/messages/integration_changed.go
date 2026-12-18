package messages

import "busypeople.tech/server/pkg/types"

// IntegrationChanged is published on the chat channel, routed by
// workspace, when an integration of the workspace is added, changes
// (manifest, approval, setup, secret, warning) or is removed, for the
// sockets of its admins: they read it back through REST.
type IntegrationChanged struct {
	WorkspaceID   types.IDV7 `json:"workspace_id"`
	IntegrationID types.IDV7 `json:"integration_id"`
	// Removed tells the integration was removed.
	Removed bool `json:"removed,omitempty"`
	// Admins are the workspace's admins, who get the frame.
	Admins []types.IDV7 `json:"admins"`
}

// GetType returns the type of the message.
func (m *IntegrationChanged) GetType() Type {
	return TypeIntegrationChanged
}
