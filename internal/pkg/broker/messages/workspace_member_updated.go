package messages

import (
	"busypeople.tech/server/pkg/types"
)

// WorkspaceMemberUpdated is published on the chat channel, routed by
// workspace, when a member's workspace names, position or picture change: it
// carries them after the change, for the workspace's sockets.
type WorkspaceMemberUpdated struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
	Title       string     `json:"title,omitempty"`
	FirstName   string     `json:"first_name,omitempty"`
	MiddleName  string     `json:"middle_name,omitempty"`
	LastName    string     `json:"last_name,omitempty"`
	Nickname    string     `json:"nickname,omitempty"`
	Position    *string    `json:"position,omitempty"`
	// Picture is the member's profile picture, nil without one or when
	// the workspace does not use them.
	Picture *MemberPicture `json:"picture,omitempty"`
	// Bot is set for an integration's bot: its integration may have
	// changed (name, handle, logo, scopes), which the names do not carry.
	Bot bool `json:"bot,omitempty"`
}

// MemberPicture is a member's profile picture: its file and dominant
// colour.
type MemberPicture struct {
	ID    types.IDV7 `json:"id"`
	Color string     `json:"color"`
}

// GetType returns the type of the message.
func (m *WorkspaceMemberUpdated) GetType() Type {
	return TypeWorkspaceMemberUpdated
}
