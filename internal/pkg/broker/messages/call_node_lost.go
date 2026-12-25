package messages

import "busypeople.tech/server/pkg/types"

// CallNodeLost is published on the normal channel for each call going on on
// an SFU that is gone. The chats module ends the call (`empty`).
type CallNodeLost struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	CallID      types.IDV7 `json:"call_id"`
}

// NewCallNodeLost creates a CallNodeLost message.
func NewCallNodeLost(workspace, call types.IDV7) Message {
	return &CallNodeLost{WorkspaceID: workspace, CallID: call}
}

// GetType returns the type of the message.
func (m *CallNodeLost) GetType() Type {
	return TypeCallNodeLost
}
