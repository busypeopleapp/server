package chats

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// GetChatsInput lists the caller's chats.
type GetChatsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Kind         string `description:"Only chats of this kind"              query:"kind"          validate:"omitempty,oneof=direct group channel topic"`
	WithHidden   bool   `description:"Also return the chats the caller hid" query:"with_hidden"`
	WithArchived bool   `description:"Also return archived chats"           query:"with_archived"`
}

// GetDirectoryInput lists the public channels of the workspace.
type GetDirectoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Name  string `description:"Part of the channel name"                                                                   query:"name"  transform:"trimSpaces"`
	Order string `description:"Sort order: name (the default channel first, then by name) or members (most members first)" query:"order"                        validate:"omitempty,oneof=name members" default:"name"`
}

// PostChatInput creates a channel (workspace admins) or a group, always
// private (end-to-end encrypted).
type PostChatInput struct {
	workspace.AuthenticatedWorkspaceUser

	Kind             string       `description:"channel or group"                                                                                    json:"kind"                         validate:"required,oneof=channel group"`
	Name             string       `description:"Name, up to 80 characters; required for a channel"                                                   json:"name,omitempty"               validate:"max=320"`
	Description      string       `description:"Channel description, up to 1024 characters"                                                          json:"description,omitempty"        validate:"max=4096"`
	Visibility       string       `description:"Channel visibility: public (anyone joins), closed (on invitation) or private (end-to-end encrypted)" json:"visibility,omitempty"         validate:"omitempty,oneof=public closed private"`
	MembersCanInvite bool         `description:"Whether channel members can invite others"                                                           json:"members_can_invite,omitempty"`
	Members          []types.IDV7 `description:"People to add beside the caller; pending in a private chat"                                          json:"members,omitempty"            validate:"max=500"`
}

// PostTopicInput opens the topic of a task.
type PostTopicInput struct {
	workspace.AuthenticatedWorkspaceUser

	Task types.IDV7 `description:"The task" json:"task" validate:"required"`
}

// PostDirectInput opens the direct chat with someone.
type PostDirectInput struct {
	workspace.AuthenticatedWorkspaceUser

	User types.IDV7 `description:"The other person" json:"user" validate:"required"`
}

// GetChatInput reads a chat.
type GetChatInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the chat"`
}

// PatchChatInput changes a chat.
type PatchChatInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID               types.IDV7 `path:"id" description:"Identifier of the chat"`
	Name             *string    `          description:"New name"                                  json:"name,omitempty"               validate:"omitempty,max=320"`
	Description      *string    `          description:"New description (empty string removes it)" json:"description,omitempty"        validate:"omitempty,max=4096"`
	Visibility       *string    `          description:"New channel visibility: public or closed"  json:"visibility,omitempty"         validate:"omitempty,oneof=public closed private"`
	MembersCanInvite *bool      `          description:"Whether channel members can invite others" json:"members_can_invite,omitempty"`
	Archived         *bool      `          description:"Archive (true) or unarchive (false)"       json:"archived,omitempty"`
}

// DeleteChatInput deletes a chat.
type DeleteChatInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the chat"`
}

// GetMembersInput lists the members of a chat.
type GetMembersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID types.IDV7 `path:"id" description:"Identifier of the chat"`
}

// PostMembersInput adds people to a chat.
type PostMembersInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID    types.IDV7   `path:"id" description:"Identifier of the chat"`
	Users []types.IDV7 `          description:"People to add (up to 100)" json:"users" validate:"required,min=1,max=100"`
}

// PatchMemberInput changes the role of a channel member.
type PatchMemberInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	UserID types.IDV7 `path:"user_id" description:"Identifier of the member"`
	Role   string     `               description:"admin or member"          json:"role" validate:"required,oneof=admin member"`
}

// DeleteMemberInput removes someone from a chat.
type DeleteMemberInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	UserID types.IDV7 `path:"user_id" description:"Identifier of the member"`
}

// ChatActionInput is a caller's action on a chat (join, leave).
type ChatActionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the chat"`
}

// PatchPrefsInput changes the caller's preferences for a chat.
type PatchPrefsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id" description:"Identifier of the chat"`
	Notify     *string    `          description:"Notifications: all, mentions or none"                                                        json:"notify,omitempty"      validate:"omitempty,oneof=all mentions none"`
	Muted      *bool      `          description:"Mute notifications (true) or unmute them (false); without muted_until, until turned back on" json:"muted,omitempty"`
	MutedUntil *time.Time `          description:"End of the mute; alone, it mutes too"                                                        json:"muted_until,omitempty"`
	Hidden     *bool      `          description:"Hide the chat from the list (or show it)"                                                    json:"hidden,omitempty"`
}

// GetBansInput lists the bans of a channel.
type GetBansInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID types.IDV7 `path:"id" description:"Identifier of the chat"`
}

// BanInput bans or unbans someone from a channel.
type BanInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// GetMessagesInput reads a page of a chat's timeline.
type GetMessagesInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7     `path:"id" description:"Identifier of the chat"`
	Before int64          `          description:"Messages before this seq; without before, after and around, the latest messages" query:"before" validate:"min=0"`
	After  int64          `          description:"Messages after this seq (0: from the first message)"                             query:"after"  validate:"min=-1"        default:"-1"`
	Around types.NullIDV7 `          description:"Messages around this message (around its thread root for a reply)"               query:"around"`
	Limit  int32          `          description:"Number of messages, up to 200"                                                   query:"limit"  validate:"min=0,max=200"`
}

// PostMessageInput posts a message.
type PostMessageInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7    `path:"id" description:"Identifier of the chat"`
	MessageID  types.IDV7    `          description:"Identifier of the message, a UUIDv7 generated by the client less than 5 minutes ago. Sending it again returns the stored message." json:"id"                    validate:"required"`
	Body       string        `          description:"Text in light Markdown; mentions are <@user-id>, @channel and @here. May be empty with files"                                      json:"body"                  validate:"max=65536"`
	ThreadRoot *types.IDV7   `          description:"Reply in the thread of this message"                                                                                               json:"thread_root,omitempty"`
	ReplyTo    *types.IDV7   `          description:"Quote this message of the chat"                                                                                                    json:"reply_to,omitempty"`
	Files      []types.IDV7  `          description:"Files to attach, in order: files the caller registered for this chat (POST /files with chat) and uploaded"                         json:"files,omitempty"       validate:"max=100"`
	Voice      *VoiceInput   `          description:"Makes the message a voice message; its only file is the audio"                                                                     json:"voice,omitempty"`
	Poll       *PollInput    `          description:"Makes the message a poll; its body is the question"                                                                                json:"poll,omitempty"`
	Ciphertext []byte        `          description:"Encrypted message (base64), the only content private chats take: no body, files or poll then"                                      json:"ciphertext,omitempty"  validate:"max=65536"`
	Epoch      *int64        `          description:"MLS epoch whose keys encrypted the message; required with ciphertext"                                                              json:"epoch,omitempty"`
	Generation *int64        `          description:"The chat's current MLS group generation (mls_generation), whose keys encrypted the message; required with ciphertext"              json:"generation,omitempty"`
	Actions    []ActionInput `          description:"Buttons under the message, up to 5: only for the bot of an integration"                                                            json:"actions,omitempty"     validate:"max=5,dive"`
	Dimmed     bool          `          description:"Shows the message greyed, as no longer to be dealt with: only for the bot of an integration, and not on a poll"                    json:"dimmed,omitempty"`
}

// VoiceInput describes a voice message, as the client measured it.
type VoiceInput struct {
	DurationMs int32 `description:"Duration in milliseconds, up to 15 minutes"          json:"duration_ms"        validate:"min=1,max=900000"`
	Waveform   []int `description:"Loudness over time, up to 256 samples from 0 to 255" json:"waveform,omitempty" validate:"max=256,dive,min=0,max=255"`
}

// ActionInput is a button under a bot's message.
type ActionInput struct {
	Name      map[string]string  `description:"What the button shows, by locale, en_US required: up to 64 characters each"                                               json:"name"                 validate:"required,max=100"`
	Style     string             `description:"How it looks: primary, danger or info; plain when absent"                                                                 json:"style,omitempty"      validate:"omitempty,oneof=primary danger info"`
	Icon      *ActionIconInput   `description:"An icon beside the name: it only decorates, and an app that does not know it leaves it out"                               json:"icon,omitempty"       validate:"omitempty"`
	Target    *ActionTargetInput `description:"What it does: required, unless disabled"                                                                                  json:"target,omitempty"     validate:"omitempty"`
	Disabled  bool               `description:"Only shows the name, greyed out, and does nothing: without target, expires_at nor once"                                   json:"disabled,omitempty"`
	ExpiresAt *time.Time         `description:"When it stops working; never when absent"                                                                                 json:"expires_at,omitempty"`
	Once      bool               `description:"For a callback or a form: it works for the first person who uses it (or completes the form) only, and then shows who did" json:"once,omitempty"`
}

// ActionIconInput is the icon of a button. What it holds is checked with the
// rest of the button, for the integration to get every problem at once.
type ActionIconInput struct {
	Name     string `description:"The name of a Lucide icon, such as bot: up to 64 lowercase letters, digits and dashes" json:"name"`
	Position string `description:"The side of the name it is on: left (when absent) or right"                            json:"position,omitempty"`
}

// ActionTargetInput is what a button does.
type ActionTargetInput struct {
	Type string          `description:"page, task, chat, event or project (open the one of id, which the bot must see), url (open url), settings (the integration's own settings) or integration (its page), both for workspace admins, reminders (the reader's), callback (send message.action to the integration, with key) or form (open a form of the integration, with key)" json:"type"           validate:"required,oneof=page task chat event project url settings integration reminders callback form"`
	ID   *types.IDV7     `description:"The page, task, chat, event or project to open"                                                                                                                                                                                                                                                                                            json:"id,omitempty"`
	URL  string          `description:"The https address to open"                                                                                                                                                                                                                                                                                                                 json:"url,omitempty"  validate:"max=2048"`
	Key  string          `description:"What the integration calls the callback or the form, unique in the message: up to 128 bytes"                                                                                                                                                                                                                                               json:"key,omitempty"  validate:"max=128"`
	Form json.RawMessage `description:"The first form, up to 8 KiB, as described by the JSON Schema of the bot forms (pkg/integration/forms/protocol); the integration is asked for it (form.opened) when absent"                                                                                                                                                                 json:"form,omitempty"`
}

// PostActionInput uses a callback of a bot's message.
type PostActionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the message"`
	Key       string     `                  description:"The key of the callback"   json:"key" validate:"required,max=128"`
}

// PostFormInput opens the form of a button of a bot's message.
type PostFormInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the message"`
	Key       string     `                  description:"The key of the button"     json:"key" validate:"required,max=128"`
}

// FormInput designates a form its caller opened.
type FormInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the form"`
}

// PostSubmissionInput submits a form.
type PostSubmissionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7      `path:"id" description:"Identifier of the form"`
	Submission int32           `          description:"The last submission known, plus one: it stops a form from being sent twice"         json:"submission"       validate:"min=1,max=1000"`
	Button     string          `          description:"The id of the submit button pressed"                                                json:"button"           validate:"required,max=64"`
	Values     json.RawMessage `          description:"The values by input id, up to 256 KiB: strings, numbers, booleans, or lists of ids" json:"values,omitempty"`
}

// PutFormInput is what an integration answers to a form.
type PutFormInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7      `path:"id" description:"Identifier of the form"`
	Submission *int32          `          description:"The number of the event it answers: 0 for form.opened"                                                                                 json:"submission"        validate:"required"`
	Result     string          `          description:"form (the first form, or the next step), errors (the same form, to correct) or done (the end)"                                         json:"result"            validate:"required"`
	Form       json.RawMessage `          description:"For form: the form, up to 64 KiB, as described by the JSON Schema of the bot forms (pkg/integration/forms/protocol)"                   json:"form,omitempty"`
	Errors     json.RawMessage `          description:"For errors: what is wrong, by input id, each by locale, en_US required: up to 300 characters"                                          json:"errors,omitempty"`
	Message    json.RawMessage `          description:"For errors and done: what to tell the person, by locale, en_US required: up to 300 characters"                                         json:"message,omitempty"`
	Open       json.RawMessage `          description:"For done: what to open, {type, id} of a page, task, chat, event or project that the bot sees, or {type: url, url} of an https address" json:"open,omitempty"`
}

// MessageInput designates a message of a chat.
type MessageInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the message"`
}

// PatchMessageInput edits a message.
type PatchMessageInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7    `path:"id"         description:"Identifier of the chat"`
	MessageID  types.IDV7    `path:"message_id" description:"Identifier of the message"`
	Body       string        `                  description:"New text"                                                                                                                                                                                                                                                                                                 json:"body,omitempty"       validate:"max=65536"`
	Ciphertext []byte        `                  description:"New ciphertext (base64) of an encrypted message"                                                                                                                                                                                                                                                          json:"ciphertext,omitempty" validate:"max=65536"`
	Epoch      int64         `                  description:"MLS epoch whose keys encrypted the new ciphertext"                                                                                                                                                                                                                                                        json:"epoch,omitempty"      validate:"min=0"`
	Generation *int64        `                  description:"The chat's current MLS group generation (mls_generation), whose keys encrypted the new ciphertext; required with ciphertext"                                                                                                                                                                              json:"generation,omitempty"`
	Actions    []ActionInput `                  description:"The buttons of a bot's message, in place of its current ones: an empty list removes them, and they stay when absent. The text may be left out with them"                                                                                                                                                  json:"actions,omitempty"    validate:"max=5,dive"`
	Files      []types.IDV7  `                  description:"The attachments, in order, in place of the current ones: an empty list removes them, and they stay when absent. Those the message does not have yet follow the rules of a new message's. A message keeps text or files; the text may be left out with them. Not for a voice message nor an encrypted one" json:"files,omitempty"      validate:"max=100"`
	Dimmed     *bool         `                  description:"Whether a bot's message is shown greyed, as no longer to be dealt with: false shows it as usual again, and it stays as it is when absent. The text may be left out with it"                                                                                                                               json:"dimmed,omitempty"`
}

// PostCommitInput posts an MLS commit to a private chat's group.
type PostCommitInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7     `path:"id" description:"Identifier of the chat"`
	Device     types.IDV7     `          description:"The caller's device that made the commit"                                               json:"device"             validate:"required"`
	Generation *int64         `          description:"Generation of the group the commit applies to: the chat's current one (mls_generation)" json:"generation"         validate:"required,min=0"`
	Epoch      int64          `          description:"Epoch the commit applies to: the chat's current one"                                    json:"epoch"              validate:"min=0"`
	Commit     []byte         `          description:"MLS commit (base64)"                                                                    json:"commit"             validate:"required"`
	Welcomes   []WelcomeInput `          description:"Welcomes of the devices the commit adds; their owners stop pending"                     json:"welcomes,omitempty" validate:"max=500,dive"`
}

// WelcomeInput is an MLS welcome for a device a commit adds.
type WelcomeInput struct {
	Device  types.IDV7 `description:"The device added"     json:"device"  validate:"required"`
	Welcome []byte     `description:"MLS welcome (base64)" json:"welcome" validate:"required"`
}

// GetCommitsInput lists the MLS commits of a private chat.
type GetCommitsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID    types.IDV7 `path:"id" description:"Identifier of the chat"`
	From  int64      `          description:"First epoch"                  query:"from"  validate:"min=0"`
	Limit int32      `          description:"Number of commits, up to 200" query:"limit" validate:"min=0,max=200"`
}

// GetWelcomesInput lists the MLS welcomes waiting for a device.
type GetWelcomesInput struct {
	workspace.AuthenticatedWorkspaceUser

	Device types.IDV7 `description:"The caller's device"           query:"device" validate:"required"`
	Limit  int32      `description:"Number of welcomes, up to 200" query:"limit"  validate:"min=0,max=200"`
}

// DeleteWelcomeInput drops a welcome a device processed.
type DeleteWelcomeInput struct {
	workspace.AuthenticatedWorkspaceUser

	WelcomeID types.IDV7 `path:"welcome_id" description:"Identifier of the welcome"`
	Device    types.IDV7 `                  description:"The caller's device"       query:"device" validate:"required"`
}

// GetThreadInput reads a thread.
type GetThreadInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the thread root"`
	After     int64      `                  description:"Replies after this seq"        query:"after" validate:"min=0"`
	Limit     int32      `                  description:"Number of replies, up to 200"  query:"limit" validate:"min=0,max=200"`
}

// ReactionInput adds or removes the caller's reaction.
type ReactionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the message"`
	Emoji     string     `path:"emoji"      description:"One Unicode emoji, or :shortcode: of a custom emoji of the workspace, URL-encoded"`
}

// PostReadInput moves the caller's read position in a chat.
type PostReadInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID  types.IDV7 `path:"id" description:"Identifier of the chat"`
	Seq int64      `          description:"Last change read; positions only move forward" json:"seq" validate:"min=0"`
}

// PostThreadReadInput moves the caller's read position in a thread.
type PostThreadReadInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the thread root"`
	Seq       int64      `                  description:"Last reply read; positions only move forward" json:"seq" validate:"min=0"`
}

// GetEventsInput reads the changes of a chat after a seq.
type GetEventsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID    types.IDV7 `path:"id" description:"Identifier of the chat"`
	After int64      `          description:"Last change the client has"    query:"after" validate:"min=0"`
	Limit int32      `          description:"Number of changes, up to 1000" query:"limit" validate:"min=0,max=1000"`
}

// GetSyncInput reads the state of the caller's chats.
type GetSyncInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// GetSearchInput searches messages.
type GetSearchInput struct {
	workspace.AuthenticatedWorkspaceUser

	Query  string         `query:"q"      description:"Words to find, as prefixes, regardless of case and accents" validate:"required,max=256"`
	Chat   types.NullIDV7 `query:"chat"   description:"Only in this chat"`
	Author types.NullIDV7 `query:"author" description:"Only by this person"`
	After  *time.Time     `query:"after"  description:"Only messages from this date on"`
	Before *time.Time     `query:"before" description:"Only messages before this date"`
	Sort   string         `query:"sort"   description:"recent (default) or relevant"                               validate:"omitempty,oneof=recent relevant" default:"recent"`
	Offset int32          `query:"offset" description:"Results to skip"                                            validate:"min=0,max=10000"`
	Limit  int32          `query:"limit"  description:"Number of results, up to 100"                               validate:"min=0,max=100"`
}

// PollInput describes a new poll.
type PollInput struct {
	Options   []string `description:"Options, 2 to 20, up to 200 characters each" json:"options"             validate:"min=2,max=20,dive,max=800"`
	Multiple  bool     `description:"Whether several options can be chosen"       json:"multiple,omitempty"`
	Anonymous bool     `description:"Whether voters are hidden"                   json:"anonymous,omitempty"`
	// OpenOptions lets those who answer add options.
	OpenOptions bool       `description:"Whether those who answer can add options, up to 20" json:"open_options,omitempty"`
	ClosesAt    *time.Time `description:"When the poll closes"                               json:"closes_at,omitempty"`
}

// PostPollOptionInput adds an option to a poll.
type PostPollOptionInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the poll message"`
	Text      string     `                  description:"The option, up to 200 characters" json:"text" validate:"required,max=800"`
}

// PutVotesInput replaces the caller's votes on a poll.
type PutVotesInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID        types.IDV7 `path:"id"         description:"Identifier of the chat"`
	MessageID types.IDV7 `path:"message_id" description:"Identifier of the poll message"`
	Options   []int      `                  description:"Indexes of the chosen options; one unless the poll allows several" json:"options" validate:"min=1,max=20"`
}

// GetNotificationsInput reads the caller's chat notification preferences.
type GetNotificationsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PutNotificationsInput changes the caller's chat notification
// preferences.
type PutNotificationsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Email string `description:"Emails about unread messages: batched (a little after they arrive, at most hourly, when not online), daily (one digest a day) or off" json:"email" validate:"required,oneof=batched daily off"`
}

// PostCallInput starts a call, or joins the one going on.
type PostCallInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id" description:"Identifier of the chat"`
	Kind   string     `          description:"audio or video"                                                 json:"kind"   validate:"required,oneof=audio video"`
	Device string     `          description:"Identifier of the caller's device, telling their devices apart" json:"device" validate:"required,max=64"`
}

// CallInput designates a call of a chat.
type CallInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	CallID types.IDV7 `path:"call_id" description:"Identifier of the call"`
}

// PostCallGuestsInput invites people from outside the workspace to a call.
type PostCallGuestsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	CallID types.IDV7 `path:"call_id" description:"Identifier of the call"`
	Emails []string   `               description:"Email addresses of people who are not members of the workspace, ignoring case; 5 at most in the call" json:"emails" validate:"required,min=1,max=20"`
}

// CallGuestInput names an invitation to a call.
type CallGuestInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"         description:"Identifier of the chat"`
	CallID     types.IDV7 `path:"call_id"    description:"Identifier of the call"`
	Invitation types.IDV7 `path:"invitation" description:"Identifier of the invitation"`
}

// PostCallBotInput invites a bot to a call.
type PostCallBotInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID      types.IDV7  `path:"id"      description:"Identifier of the chat"`
	CallID  types.IDV7  `path:"call_id" description:"Identifier of the call"`
	Bot     types.IDV7  `               description:"The bot, a member of the workspace whose bot.can_join_calls is true"                                             json:"bot"               validate:"required"`
	Project *types.IDV7 `               description:"A project the call is about, told to the bot when it sees it (project_hidden otherwise); the caller must see it" json:"project,omitempty"`
}

// CallBotInput designates a bot in a call.
type CallBotInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	CallID types.IDV7 `path:"call_id" description:"Identifier of the call"`
	Bot    types.IDV7 `path:"bot"     description:"The id of the bot in the call's bots"`
}

// PutCallConsentInput answers a bot of a call.
type PutCallConsentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	CallID types.IDV7 `path:"call_id" description:"Identifier of the call"`
	Bot    types.IDV7 `path:"bot"     description:"The id of the bot in the call's bots"`
	Answer string     `               description:"accepted (the bot gets the caller's audio) or refused" json:"answer" validate:"required,oneof=accepted refused"`
}

// CallDeviceInput designates a device of the caller in a call.
type CallDeviceInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the chat"`
	CallID types.IDV7 `path:"call_id" description:"Identifier of the call"`
	Device string     `               description:"Identifier of the caller's device" json:"device" validate:"required,max=64"`
}

// GetCallsInput lists the calls of a chat.
type GetCallsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id" description:"Identifier of the chat"`
	Offset int32      `          description:"Calls to skip"              query:"offset" validate:"min=0,max=10000"`
	Limit  int32      `          description:"Number of calls, up to 100" query:"limit"  validate:"min=0,max=100"`
}

// GetBackgroundsInput lists the call backgrounds the caller sees.
type GetBackgroundsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PostBackgroundInput makes an uploaded image one of the caller's call
// backgrounds.
type PostBackgroundInput struct {
	workspace.AuthenticatedWorkspaceUser

	File   types.IDV7 `json:"file"   description:"Ready image file the caller registered with background: true" validate:"required"`
	Shared bool       `json:"shared" description:"Share it with the workspace"`
}

// PatchBackgroundInput shares a call background, or stops sharing it.
type PatchBackgroundInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id" description:"Identifier of the background (its file's)"`
	Shared *bool      `          description:"Share it with the workspace (true) or stop (false)" json:"shared" validate:"required"`
}

// BackgroundInput names a call background.
type BackgroundInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the background (its file's)"`
}
