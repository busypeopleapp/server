package messages

import (
	"time"

	"busypeople.tech/server/pkg/types"
)

// WorkspaceEmojiChanged is published on the chat channel, routed by
// workspace, once a custom emoji was added to a workspace or deleted from
// it, for the workspace's sockets.
type WorkspaceEmojiChanged struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	// Action is "added" or "deleted".
	Action    string `json:"action"`
	Shortcode string `json:"shortcode"`
	// File, CreatedBy and CreatedAt describe an added emoji.
	File      types.NullIDV7 `json:"file,omitzero"`
	CreatedBy types.NullIDV7 `json:"created_by,omitzero"`
	CreatedAt time.Time      `json:"created_at,omitzero"`
}

// GetType returns the type of the message.
func (m *WorkspaceEmojiChanged) GetType() Type {
	return TypeWorkspaceEmojiChanged
}
