package messages

import (
	"encoding/json"

	"busypeople.tech/server/pkg/types"
)

// CalendarEvent is published on the calendars channel, routed by
// workspace, for every change of a calendar or its events, so clients
// refresh what they show live. It carries the kind of change and
// identifiers, never what an event says: clients read it back through the
// REST API, which shows each reader what they may see.
type CalendarEvent struct {
	WorkspaceID types.IDV7      `json:"workspace_id"`
	CalendarID  types.IDV7      `json:"calendar_id"`
	EventType   string          `json:"event_type"`
	Data        json.RawMessage `json:"data,omitempty"`
}

// NewCalendarEvent creates a CalendarEvent message.
func NewCalendarEvent(workspace, calendar types.IDV7, eventType string, data json.RawMessage) Message {
	return &CalendarEvent{
		WorkspaceID: workspace,
		CalendarID:  calendar,
		EventType:   eventType,
		Data:        data,
	}
}

// GetType returns the type of the message.
func (m *CalendarEvent) GetType() Type {
	return TypeCalendarEvent
}
