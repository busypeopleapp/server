package messages

import "busypeople.tech/server/pkg/types"

// CallDeviceLeft is published on the normal channel by the SFU when a
// device's session ended for good: its socket dropped and it did not come
// back within the grace period. The chats module makes the device leave
// the call, as if it had called leave itself.
type CallDeviceLeft struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	// ChatID is none for a call of a calendar event.
	ChatID types.IDV7 `json:"chat_id,omitzero"`
	CallID types.IDV7 `json:"call_id"`
	UserID types.IDV7 `json:"user_id"`
	Device string     `json:"device"`
	// Guest tells the user is a guest, from outside the workspace.
	Guest bool `json:"guest,omitempty"`
}

// NewCallDeviceLeft creates a CallDeviceLeft message.
func NewCallDeviceLeft(workspace, chat, call, user types.IDV7, device string, guest bool) Message {
	return &CallDeviceLeft{
		WorkspaceID: workspace,
		ChatID:      chat,
		CallID:      call,
		UserID:      user,
		Device:      device,
		Guest:       guest,
	}
}

// GetType returns the type of the message.
func (m *CallDeviceLeft) GetType() Type {
	return TypeCallDeviceLeft
}
