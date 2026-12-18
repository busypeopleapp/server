package messages

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/pkg/types"
)

// IntegrationSource is published on the normal channel, in the
// transaction of a change of a workspace its integrations may hear about
// (see the integrationevents README): the integrations package turns it
// into an event for each integration that asked for it and may see it.
type IntegrationSource struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	// Event is the integration event, e.g. `task.updated`.
	Event string `json:"event"`
	// ActorID is who made the change; null for the system.
	ActorID types.NullIDV7 `json:"actor_id,omitzero"`
	// ScopeID holds the object: its project, chat or calendar; null for a
	// page or a file.
	ScopeID types.NullIDV7 `json:"scope_id,omitzero"`
	// ObjectID is what changed: the task, message, chat, page, calendar
	// event or file.
	ObjectID types.IDV7 `json:"object_id"`
	// Users are the users the change is about: the members added to or
	// removed from a chat, the people invited to an event.
	Users []types.IDV7 `json:"users,omitempty"`
	// Changes names what changed, for an update.
	Changes []string `json:"changes,omitempty"`
	// Data is the object as the change gave it, when it did.
	Data json.RawMessage `json:"data,omitempty"`
	// At is when the change was made.
	At time.Time `json:"at"`
}

// GetType returns the type of the message.
func (m *IntegrationSource) GetType() Type {
	return TypeIntegrationSource
}
