package messages

import "busypeople.tech/server/pkg/types"

// WorkspaceAddedBot represents a message sent when the bot of an
// integration has been added to a workspace, or brought back. It is not a
// WorkspaceAddedMember: a bot is not welcomed by mail and joins no channel.
type WorkspaceAddedBot struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	UserID      types.IDV7 `json:"user_id"`
}

// NewWorkspaceAddedBot creates a new WorkspaceAddedBot message.
func NewWorkspaceAddedBot(workspace, bot types.IDV7) Message {
	return &WorkspaceAddedBot{
		WorkspaceID: workspace,
		UserID:      bot,
	}
}

// GetType returns the type of the message.
func (m *WorkspaceAddedBot) GetType() Type {
	return TypeWorkspaceAddedBot
}
