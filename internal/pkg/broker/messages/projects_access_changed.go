package messages

import "busypeople.tech/server/pkg/types"

// ProjectsAccessChanged is published on the projects channel, routed by
// workspace, when a user gains or loses projects through a project group
// (added to or removed from a group, a group deleted). Realtime relays it
// to the user's own sockets as a `projects.access.changed` frame.
type ProjectsAccessChanged struct {
	WorkspaceID types.IDV7   `json:"workspace_id"`
	UserID      types.IDV7   `json:"user_id"`
	Gained      []types.IDV7 `json:"gained,omitempty"`
	Lost        []types.IDV7 `json:"lost,omitempty"`
}

// GetType returns the type of the message.
func (*ProjectsAccessChanged) GetType() Type { return TypeProjectsAccessChanged }
