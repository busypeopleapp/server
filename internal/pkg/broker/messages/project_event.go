package messages

import (
	"encoding/json"

	"busypeople.tech/server/pkg/types"
)

// ProjectEvent is published on the projects channel, routed by workspace,
// for every change of a project, its boards, statuses, milestones, labels,
// sprints or tasks, so clients refresh what they show live. It carries the
// kind of change and identifiers, not the changed objects: clients read
// them back through the REST API.
type ProjectEvent struct {
	WorkspaceID types.IDV7      `json:"workspace_id"`
	ProjectID   types.IDV7      `json:"project_id"`
	EventType   string          `json:"event_type"`
	Data        json.RawMessage `json:"data,omitempty"`
	// Recipients restricts the event to these users (a private project's
	// members and the workspace admins, an unshared board's owner); empty
	// means every member of the workspace.
	Recipients []types.IDV7 `json:"recipients,omitempty"`
}

// NewProjectEvent creates a ProjectEvent message.
func NewProjectEvent(
	workspace, project types.IDV7,
	eventType string,
	data json.RawMessage,
	recipients []types.IDV7,
) Message {
	return &ProjectEvent{
		WorkspaceID: workspace,
		ProjectID:   project,
		EventType:   eventType,
		Data:        data,
		Recipients:  recipients,
	}
}

// GetType returns the type of the message.
func (m *ProjectEvent) GetType() Type {
	return TypeProjectEvent
}
