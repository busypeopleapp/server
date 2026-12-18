package messages

import "busypeople.tech/server/pkg/types"

// CallEnded is published on the chat channel, routed by workspace, when the
// call of a calendar event ends: the SFU closes its room. The calls of
// chats end with their chat's `call.ended` event.
type CallEnded struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	CallID      types.IDV7 `json:"call_id"`
	// Reason is why it ended.
	Reason string `json:"reason"`
}

// NewCallEnded creates a CallEnded message.
func NewCallEnded(workspace, call types.IDV7, reason string) Message {
	return &CallEnded{WorkspaceID: workspace, CallID: call, Reason: reason}
}

// GetType returns the type of the message.
func (m *CallEnded) GetType() Type {
	return TypeCallEnded
}
