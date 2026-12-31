package integration

// Scope is what an integration may read or write: `<area>:read` or
// `<area>:write`. A write scope includes its read scope. Every scope
// applies only to what the bot can see.
type Scope string

// The scopes, a read and a write per area.
const (
	// TasksRead reads projects, tasks, comments, labels, milestones,
	// sprints and activities.
	TasksRead Scope = "tasks:read"
	// TasksWrite creates and updates tasks, comments, reacts, moves and
	// assigns.
	TasksWrite Scope = "tasks:write"
	// ChatsRead reads the channels and messages of the chats the bot is
	// in (never encrypted ones).
	ChatsRead Scope = "chats:read"
	// ChatsWrite posts and replies, reacts, edits or deletes the bot's
	// own messages.
	ChatsWrite Scope = "chats:write"
	// PagesRead reads pages and folders, their versions and comments.
	PagesRead Scope = "pages:read"
	// PagesWrite creates pages, saves new versions and comments.
	PagesWrite Scope = "pages:write"
	// CalendarsRead reads calendars and their events.
	CalendarsRead Scope = "calendars:read"
	// CalendarsWrite creates, updates and answers calendar events.
	CalendarsWrite Scope = "calendars:write"
	// FilesRead lists, searches, reads and downloads the workspace's
	// files.
	FilesRead Scope = "files:read"
	// FilesWrite uploads files and deletes the ones the bot uploaded.
	FilesWrite Scope = "files:write"
	// CallsRead joins the calls the bot is invited to, and gets the audio
	// of the people who accept it (package call). Bots only listen: there
	// is no write scope.
	CallsRead Scope = "calls:read"
)

// EventType is the type of an event an integration may receive.
type EventType string

// The events. Each needs the read scope of its area in the manifest, but
// [EventBotMentioned] (any read scope) and the installation events
// (none).
const (
	// EventBotMentioned is someone mentioning the bot in a message, a
	// task comment or a page comment it can see ([Mention]).
	EventBotMentioned EventType = "bot.mentioned"
	// EventTaskCreated is a task or sub-task created ([TaskEvent]).
	EventTaskCreated EventType = "task.created"
	// EventTaskUpdated is a task changed, one event per change; its
	// changes name it ([TaskEvent]).
	EventTaskUpdated EventType = "task.updated"
	// EventTaskDeleted is a task deleted ([TaskDeletedEvent]).
	EventTaskDeleted EventType = "task.deleted"
	// EventTaskCommented is a comment on a task ([TaskCommentedEvent]).
	EventTaskCommented EventType = "task.commented"
	// EventTaskAssigned is a task assigned to the bot ([TaskEvent]).
	EventTaskAssigned EventType = "task.assigned"
	// EventMessageCreated is a message posted in a chat the bot is in
	// ([MessageEvent]).
	EventMessageCreated EventType = "message.created"
	// EventMessageUpdated is a message edited ([MessageEvent]).
	EventMessageUpdated EventType = "message.updated"
	// EventMessageDeleted is a message deleted ([MessageEvent]).
	EventMessageDeleted EventType = "message.deleted"
	// EventMessageAction is someone using a [Callback] action of one of
	// the bot's messages ([MessageActionEvent]).
	EventMessageAction EventType = "message.action"
	// EventFormOpened is someone opening a form of the bot whose button came
	// without it ([FormEvent]).
	EventFormOpened EventType = "form.opened"
	// EventFormSubmitted is someone submitting a form of the bot
	// ([FormEvent]).
	EventFormSubmitted EventType = "form.submitted"
	// EventChatMemberAdded is members joining a chat the bot is in, or
	// the bot joining one ([ChatMembersEvent]).
	EventChatMemberAdded EventType = "chat.member_added"
	// EventChatMemberRemoved is members leaving a chat the bot is in, or
	// the bot leaving one ([ChatMembersEvent]).
	EventChatMemberRemoved EventType = "chat.member_removed"
	// EventPageCreated is a page created ([PageEvent]).
	EventPageCreated EventType = "page.created"
	// EventPageUpdated is a page renamed, moved, trashed, restored, or a
	// version of its content saved ([PageEvent]).
	EventPageUpdated EventType = "page.updated"
	// EventPageCommented is a comment on a page ([PageCommentedEvent]).
	EventPageCommented EventType = "page.commented"
	// EventPageApproved is a version of a page approved, by a member or
	// by a guest, and again when they change their note
	// ([PageApprovedEvent]).
	EventPageApproved EventType = "page.approved"
	// EventCalendarEventCreated is a calendar event created
	// ([CalendarEventEvent]).
	EventCalendarEventCreated EventType = "event.created"
	// EventCalendarEventUpdated is a calendar event changed
	// ([CalendarEventEvent]).
	EventCalendarEventUpdated EventType = "event.updated"
	// EventCalendarEventInvited is the bot invited to a calendar event
	// ([CalendarEventEvent]).
	EventCalendarEventInvited EventType = "event.invited"
	// EventFileCreated is a file of the workspace's library uploaded
	// ([FileEvent]).
	EventFileCreated EventType = "file.created"
	// EventFileDeleted is a file of the workspace's library deleted
	// ([FileEvent]).
	EventFileDeleted EventType = "file.deleted"
	// EventCallInvited is the bot invited to a call: it has 1 minute to
	// join ([CallInvitedEvent]).
	EventCallInvited EventType = "call.invited"
	// EventCallConsentChanged is someone in the call answering whether
	// the bot gets their audio ([CallConsentEvent]).
	EventCallConsentChanged EventType = "call.consent_changed"
	// EventCallBotRemoved is the bot no longer in a call, or its
	// invitation over ([CallBotRemovedEvent]).
	EventCallBotRemoved EventType = "call.bot_removed"
	// EventCallEnded is the end of a call the bot was in, or invited to
	// ([CallEndedEvent]).
	EventCallEnded EventType = "call.ended"
	// EventInstallationUpdated is the integration's scopes or events
	// changed ([InstallationEvent]).
	EventInstallationUpdated EventType = "installation.updated"
	// EventInstallationDeleted is the integration removed from the
	// workspace: its last event ([InstallationEvent]).
	EventInstallationDeleted EventType = "installation.deleted"
)

// knownEvents are the events the SDK knows.
var knownEvents = []EventType{
	EventBotMentioned, EventTaskCreated, EventTaskUpdated, EventTaskDeleted, EventTaskCommented, EventTaskAssigned,
	EventMessageCreated, EventMessageUpdated, EventMessageDeleted, EventMessageAction, EventFormOpened,
	EventFormSubmitted, EventChatMemberAdded, EventChatMemberRemoved,
	EventPageCreated, EventPageUpdated, EventPageCommented, EventPageApproved, EventCalendarEventCreated,
	EventCalendarEventUpdated, EventCalendarEventInvited, EventFileCreated, EventFileDeleted, EventCallInvited,
	EventCallConsentChanged, EventCallBotRemoved, EventCallEnded, EventInstallationUpdated, EventInstallationDeleted,
}
