package messages

import (
	"encoding/json"

	"busypeople.tech/server/pkg/types"
)

// DocumentEvent is published on the documents channel, routed by
// workspace, for every change of the documents tree (folders, pages, their
// links), of an access, or of a page's content, so clients refresh what
// they show live. It carries the kind of change and identifiers, never
// names: clients read the change back through the REST API, which shows
// each reader what they may see.
type DocumentEvent struct {
	WorkspaceID types.IDV7      `json:"workspace_id"`
	EventType   string          `json:"event_type"`
	Data        json.RawMessage `json:"data,omitempty"`
	// Users, when set, are the only members told: a change of their own
	// (their reminders). Empty tells the whole workspace.
	Users []types.IDV7 `json:"users,omitempty"`
}

// NewDocumentEvent creates a DocumentEvent message.
func NewDocumentEvent(workspace types.IDV7, eventType string, data json.RawMessage) Message {
	return &DocumentEvent{WorkspaceID: workspace, EventType: eventType, Data: data}
}

// NewUsersDocumentEvent creates a DocumentEvent message told only to some
// members of the workspace.
func NewUsersDocumentEvent(workspace types.IDV7, users []types.IDV7, eventType string, data json.RawMessage) Message {
	return &DocumentEvent{WorkspaceID: workspace, EventType: eventType, Data: data, Users: users}
}

// GetType returns the type of the message.
func (m *DocumentEvent) GetType() Type {
	return TypeDocumentEvent
}
