package messages

import (
	"time"

	"busypeople.tech/server/pkg/types"
)

// PresenceChanged is published on the chat channel, routed by workspace,
// when a user's presence changes: one message per workspace of the user.
type PresenceChanged struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
	// Status is `online`, `away`, `dnd` or `offline`.
	Status   string     `json:"status"`
	LastSeen *time.Time `json:"last_seen,omitempty"`
	// Auto is an away the user didn't choose: every one of their sockets
	// is idle.
	Auto bool `json:"auto,omitempty"`
}

// NewPresenceChanged creates a PresenceChanged message.
func NewPresenceChanged(workspace, user types.IDV7, status string, lastSeen *time.Time, auto bool) Message {
	return &PresenceChanged{
		WorkspaceID: workspace,
		UserID:      user,
		Status:      status,
		LastSeen:    lastSeen,
		Auto:        auto,
	}
}

// GetType returns the type of the message.
func (m *PresenceChanged) GetType() Type {
	return TypePresenceChanged
}
