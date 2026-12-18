package messages

import (
	"busypeople.tech/server/pkg/types"
)

// NotificationCreated is published on the notifications channel, routed by
// workspace, when members were notified, so their clients refresh their
// inbox live. It carries the kind only: clients read their notifications
// back through the REST API.
type NotificationCreated struct {
	WorkspaceID types.IDV7   `json:"workspace_id"`
	Recipients  []types.IDV7 `json:"recipients"`
	Kind        string       `json:"kind"`
}

// NewNotificationCreated creates a NotificationCreated message.
func NewNotificationCreated(workspace types.IDV7, recipients []types.IDV7, kind string) Message {
	return &NotificationCreated{WorkspaceID: workspace, Recipients: recipients, Kind: kind}
}

// GetType returns the type of the message.
func (m *NotificationCreated) GetType() Type {
	return TypeNotificationCreated
}
