package messages

import "busypeople.tech/server/pkg/types"

// IntegrationEventStored is published on the chat channel, routed by
// workspace, in the transaction that stores an event for an integration:
// the instances holding realtime sockets of the integration read its
// events after the last one each socket got, so the message carries ids
// only.
type IntegrationEventStored struct {
	WorkspaceID   types.IDV7 `json:"workspace_id"`
	IntegrationID types.IDV7 `json:"integration_id"`
	EventID       types.IDV7 `json:"event_id"`
}

// GetType returns the type of the message.
func (m *IntegrationEventStored) GetType() Type {
	return TypeIntegrationEventStored
}
