package messages

import "busypeople.tech/server/pkg/types"

// CallQuotaReached is published on the normal channel by the SFU when it
// ended a call's room at the time its room tokens gave: the workspace ran
// out of its monthly call hours. The chats module ends the call (`quota`).
type CallQuotaReached struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	// ChatID is none for a call of a calendar event.
	ChatID types.IDV7 `json:"chat_id,omitzero"`
	CallID types.IDV7 `json:"call_id"`
}

// NewCallQuotaReached creates a CallQuotaReached message.
func NewCallQuotaReached(workspace, chat, call types.IDV7) Message {
	return &CallQuotaReached{
		WorkspaceID: workspace,
		ChatID:      chat,
		CallID:      call,
	}
}

// GetType returns the type of the message.
func (m *CallQuotaReached) GetType() Type {
	return TypeCallQuotaReached
}
