package messages

import (
	"encoding/json"

	"busypeople.tech/server/pkg/types"
)

// ChatEvent is published on the chat channel, routed by workspace, for
// every change of a chat (see the chats README). `Seq` is the change's
// number in the chat's change log; 0 for a change outside it (a deleted
// chat).
type ChatEvent struct {
	WorkspaceID types.IDV7      `json:"workspace_id"`
	ChatID      types.IDV7      `json:"chat_id"`
	Seq         int64           `json:"seq"`
	EventType   string          `json:"event_type"`
	Data        json.RawMessage `json:"data,omitempty"`
	// Recipients restricts the event to these users; empty means every
	// member of the chat.
	Recipients []types.IDV7 `json:"recipients,omitempty"`
	// Also adds users that are no longer members (a removed member).
	Also []types.IDV7 `json:"also,omitempty"`
}

// NewChatEvent creates a ChatEvent message.
func NewChatEvent(
	workspace, chat types.IDV7,
	seq int64,
	eventType string,
	data json.RawMessage,
	recipients, also []types.IDV7,
) Message {
	return &ChatEvent{
		WorkspaceID: workspace,
		ChatID:      chat,
		Seq:         seq,
		EventType:   eventType,
		Data:        data,
		Recipients:  recipients,
		Also:        also,
	}
}

// GetType returns the type of the message.
func (m *ChatEvent) GetType() Type {
	return TypeChatEvent
}
