package callbots

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/pkg/types"
)

// ListInput lists the calls of the caller, a bot.
type ListInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// BotInput designates a presence of the caller, a bot, in a call.
type BotInput struct {
	workspace.AuthenticatedWorkspaceUser

	Bot types.IDV7 `path:"bot" description:"The bot's presence in the call: the id of call.invited"`
}

// JoinInput lets the caller, a bot, in a call.
type JoinInput struct {
	workspace.AuthenticatedWorkspaceUser

	Bot        types.IDV7        `path:"bot" description:"The bot's presence in the call: the id of call.invited"`
	Device     string            `           description:"Identifier of the bot's connection: a new one takes the place of the last"                                                                                                                                              json:"device"                validate:"required,max=64"`
	Reason     map[string]string `           description:"Why the bot joins, by locale, shown to the people in the call before they let it hear them: plain text of up to 500 characters, en_US required. Only the first time: it may be left out once joined, and never changes" json:"reason,omitempty"      validate:"max=100"`
	PrivacyURL map[string]string `           description:"The https address of the bot's privacy terms, by locale, en_US required; as reason"                                                                                                                                     json:"privacy_url,omitempty" validate:"max=100"`
}

// RefuseInput makes the caller, a bot, refuse the invitation to a call.
type RefuseInput struct {
	workspace.AuthenticatedWorkspaceUser

	Bot    types.IDV7        `path:"bot" description:"The bot's presence in the call: the id of call.invited"`
	Reason map[string]string `           description:"Why the bot refuses, by locale, for who invited it: plain text of up to 500 characters, en_US required. None when absent" json:"reason,omitempty" validate:"max=100"`
}
