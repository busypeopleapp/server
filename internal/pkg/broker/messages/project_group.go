package messages

import (
	"encoding/json"

	"busypeople.tech/server/pkg/types"
)

// ProjectGroupRef identifies a project group in the messages about the
// group itself.
type ProjectGroupRef struct {
	GroupID     types.IDV7 `json:"group_id"`
	WorkspaceID types.IDV7 `json:"workspace_id"`
}

// ProjectGroupCreated is sent when a project group is created.
type ProjectGroupCreated struct{ ProjectGroupRef }

// GetType returns the type of the message.
func (*ProjectGroupCreated) GetType() Type { return TypeProjectGroupCreated }

// ProjectGroupUpdated is sent when a project group is changed.
type ProjectGroupUpdated struct{ ProjectGroupRef }

// GetType returns the type of the message.
func (*ProjectGroupUpdated) GetType() Type { return TypeProjectGroupUpdated }

// ProjectGroupDeleted is sent when a project group is deleted.
type ProjectGroupDeleted struct{ ProjectGroupRef }

// GetType returns the type of the message.
func (*ProjectGroupDeleted) GetType() Type { return TypeProjectGroupDeleted }

// ProjectGroupMemberRef identifies a member of a project group in the
// messages about its members.
type ProjectGroupMemberRef struct {
	GroupID types.IDV7 `json:"group_id"`
	UserID  types.IDV7 `json:"user_id"`
}

// ProjectGroupAddedMember is sent when a user joins a project group.
type ProjectGroupAddedMember struct{ ProjectGroupMemberRef }

// GetType returns the type of the message.
func (*ProjectGroupAddedMember) GetType() Type { return TypeProjectGroupAddedMember }

// ProjectGroupRemovedMember is sent when a user leaves a project group.
type ProjectGroupRemovedMember struct{ ProjectGroupMemberRef }

// GetType returns the type of the message.
func (*ProjectGroupRemovedMember) GetType() Type { return TypeProjectGroupRemovedMember }

// ProjectGroupGrantAdmin is sent when a member becomes admin of a project
// group.
type ProjectGroupGrantAdmin struct{ ProjectGroupMemberRef }

// GetType returns the type of the message.
func (*ProjectGroupGrantAdmin) GetType() Type { return TypeProjectGroupGrantAdmin }

// ProjectGroupRevokeAdmin is sent when a member stops being admin of a
// project group.
type ProjectGroupRevokeAdmin struct{ ProjectGroupMemberRef }

// GetType returns the type of the message.
func (*ProjectGroupRevokeAdmin) GetType() Type { return TypeProjectGroupRevokeAdmin }

// ProjectGroupEvent is published on the projects channel, routed by
// workspace, for every live change of a project group: the group itself,
// its members or its own label categories. As [ProjectEvent], it carries
// the kind of change and identifiers; clients read the rest back through
// the REST API.
type ProjectGroupEvent struct {
	WorkspaceID types.IDV7      `json:"workspace_id"`
	GroupID     types.IDV7      `json:"group_id"`
	EventType   string          `json:"event_type"`
	Data        json.RawMessage `json:"data,omitempty"`
	// Recipients restricts the event to these users (a private group's
	// members and the workspace admins); empty means every member of the
	// workspace.
	Recipients []types.IDV7 `json:"recipients,omitempty"`
}

// NewProjectGroupEvent creates a ProjectGroupEvent message.
func NewProjectGroupEvent(
	workspace, group types.IDV7,
	eventType string,
	data json.RawMessage,
	recipients []types.IDV7,
) Message {
	return &ProjectGroupEvent{
		WorkspaceID: workspace,
		GroupID:     group,
		EventType:   eventType,
		Data:        data,
		Recipients:  recipients,
	}
}

// GetType returns the type of the message.
func (*ProjectGroupEvent) GetType() Type { return TypeProjectGroupEvent }
