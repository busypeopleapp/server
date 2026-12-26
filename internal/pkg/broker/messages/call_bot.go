package messages

import (
	"busypeople.tech/server/internal/pkg/callcontrol"
	"busypeople.tech/server/pkg/types"
)

// CallBotChanged is published on the chat channel, routed by workspace, when
// a bot left a call, or people answered whether it gets their audio: the SFU
// of the call applies it.
type CallBotChanged struct {
	WorkspaceID types.IDV7             `json:"workspace_id"`
	Change      callcontrol.BotChanged `json:"change"`
}

// NewCallBotChanged creates a CallBotChanged message.
func NewCallBotChanged(workspace types.IDV7, change callcontrol.BotChanged) Message {
	return &CallBotChanged{WorkspaceID: workspace, Change: change}
}

// GetType returns the type of the message.
func (m *CallBotChanged) GetType() Type {
	return TypeCallBotChanged
}

// CallBotState is published on the normal channel when a bot reached the SFU
// of its call, or lost it.
type CallBotState struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	CallID      types.IDV7 `json:"call_id"`
	// BotID is the bot's presence in the call.
	BotID     types.IDV7 `json:"bot_id"`
	Connected bool       `json:"connected"`
	// At orders the states of a bot: the later one counts.
	At int64 `json:"at"`
}

// NewCallBotState creates a CallBotState message.
func NewCallBotState(workspace, call, bot types.IDV7, connected bool, at int64) Message {
	return &CallBotState{WorkspaceID: workspace, CallID: call, BotID: bot, Connected: connected, At: at}
}

// GetType returns the type of the message.
func (m *CallBotState) GetType() Type {
	return TypeCallBotState
}

// CallAudioRefused is published on the normal channel when a person refused
// a bot their audio with the SFU of their call, which cut it already.
type CallAudioRefused struct {
	WorkspaceID types.IDV7 `json:"workspace_id"`
	CallID      types.IDV7 `json:"call_id"`
	// BotID is the bot's presence in the call.
	BotID  types.IDV7 `json:"bot_id"`
	UserID types.IDV7 `json:"user_id"`
	// Guest tells the user is a guest, from outside the workspace.
	Guest bool `json:"guest,omitempty"`
	// Number is the last answer of theirs the SFU knew: a later one undoes
	// the refusal.
	Number int64 `json:"number"`
}

// NewCallAudioRefused creates a CallAudioRefused message.
func NewCallAudioRefused(workspace, call, bot, user types.IDV7, guest bool, number int64) Message {
	return &CallAudioRefused{
		WorkspaceID: workspace, CallID: call, BotID: bot, UserID: user, Guest: guest, Number: number,
	}
}

// GetType returns the type of the message.
func (m *CallAudioRefused) GetType() Type {
	return TypeCallAudioRefused
}
