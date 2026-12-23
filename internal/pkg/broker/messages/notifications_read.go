package messages

import "busypeople.tech/server/pkg/types"

// NotificationsRead is published on the notifications channel, routed by
// workspace, when a member marks notifications read, so their other
// devices follow. Realtime relays it to the member's own sockets as a
// `notifications.read` frame.
type NotificationsRead struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
	// IDs are the notifications marked; none for all of them.
	IDs []types.IDV7 `json:"ids,omitempty"`
}

// GetType returns the type of the message.
func (*NotificationsRead) GetType() Type { return TypeNotificationsRead }
