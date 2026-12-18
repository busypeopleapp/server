package messages

import "busypeople.tech/server/pkg/types"

// ProjectsFavoritesChanged is published on the projects channel, routed by
// workspace, when a user adds a project to their favorites or removes it.
// Realtime relays it to the user's own sockets as a
// `projects.favorites.changed` frame.
type ProjectsFavoritesChanged struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
	ProjectID   types.IDV7 `json:"project_id"`
	Favorite    bool       `json:"favorite"`
}

// GetType returns the type of the message.
func (*ProjectsFavoritesChanged) GetType() Type { return TypeProjectsFavoritesChanged }
