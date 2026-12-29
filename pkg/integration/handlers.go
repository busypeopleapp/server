package integration

import "context"

// Typed handlers: each adds its event to the manifest's events, and
// receives the event with its object decoded.

// OnMention adds a handler of bot.mentioned: someone asks the bot
// something by mentioning it. The [Mention] has its author resolved and
// answers where it was asked ([Mention.Reply]).
func (b *Bot) OnMention(fn func(ctx context.Context, m *Mention) error) {
	b.On(EventBotMentioned, func(ctx context.Context, e *Event) error {
		m, err := decodeMention(e)
		if err != nil {
			return err
		}
		m.resolveAuthor(ctx, b.opts.logger)
		return fn(ctx, m)
	})
}

// OnTaskCreated adds a handler of task.created.
func (b *Bot) OnTaskCreated(fn func(ctx context.Context, e *TaskEvent) error) {
	on(b, EventTaskCreated, decodeTaskEvent, fn)
}

// OnTaskUpdated adds a handler of task.updated; [Event.Changes] names
// the change.
func (b *Bot) OnTaskUpdated(fn func(ctx context.Context, e *TaskEvent) error) {
	on(b, EventTaskUpdated, decodeTaskEvent, fn)
}

// OnTaskAssigned adds a handler of task.assigned: a task assigned to
// the bot.
func (b *Bot) OnTaskAssigned(fn func(ctx context.Context, e *TaskEvent) error) {
	on(b, EventTaskAssigned, decodeTaskEvent, fn)
}

// OnTaskDeleted adds a handler of task.deleted.
func (b *Bot) OnTaskDeleted(fn func(ctx context.Context, e *TaskDeletedEvent) error) {
	on(b, EventTaskDeleted, decodeTaskDeletedEvent, fn)
}

// OnTaskCommented adds a handler of task.commented.
func (b *Bot) OnTaskCommented(fn func(ctx context.Context, e *TaskCommentedEvent) error) {
	on(b, EventTaskCommented, decodeTaskCommentedEvent, fn)
}

// OnMessageCreated adds a handler of message.created: every message of
// the chats the bot is in, a direct chat with the bot included.
func (b *Bot) OnMessageCreated(fn func(ctx context.Context, e *MessageEvent) error) {
	on(b, EventMessageCreated, decodeMessageEvent, fn)
}

// OnMessageUpdated adds a handler of message.updated.
func (b *Bot) OnMessageUpdated(fn func(ctx context.Context, e *MessageEvent) error) {
	on(b, EventMessageUpdated, decodeMessageEvent, fn)
}

// OnMessageDeleted adds a handler of message.deleted.
func (b *Bot) OnMessageDeleted(fn func(ctx context.Context, e *MessageEvent) error) {
	on(b, EventMessageDeleted, decodeMessageEvent, fn)
}

// OnMessageAction adds a handler of message.action: someone used a
// [Callback] action of one of the bot's messages. It needs chats:read.
func (b *Bot) OnMessageAction(fn func(ctx context.Context, e *MessageActionEvent) error) {
	on(b, EventMessageAction, decodeMessageActionEvent, fn)
}

// OnChatMemberAdded adds a handler of chat.member_added.
func (b *Bot) OnChatMemberAdded(fn func(ctx context.Context, e *ChatMembersEvent) error) {
	on(b, EventChatMemberAdded, decodeChatMembersEvent, fn)
}

// OnChatMemberRemoved adds a handler of chat.member_removed.
func (b *Bot) OnChatMemberRemoved(fn func(ctx context.Context, e *ChatMembersEvent) error) {
	on(b, EventChatMemberRemoved, decodeChatMembersEvent, fn)
}

// OnPageCreated adds a handler of page.created.
func (b *Bot) OnPageCreated(fn func(ctx context.Context, e *PageEvent) error) {
	on(b, EventPageCreated, decodePageEvent, fn)
}

// OnPageUpdated adds a handler of page.updated; [Event.Changes] names
// the change.
func (b *Bot) OnPageUpdated(fn func(ctx context.Context, e *PageEvent) error) {
	on(b, EventPageUpdated, decodePageEvent, fn)
}

// OnPageCommented adds a handler of page.commented.
func (b *Bot) OnPageCommented(fn func(ctx context.Context, e *PageCommentedEvent) error) {
	on(b, EventPageCommented, decodePageCommentedEvent, fn)
}

// OnPageApproved adds a handler of page.approved.
func (b *Bot) OnPageApproved(fn func(ctx context.Context, e *PageApprovedEvent) error) {
	on(b, EventPageApproved, decodePageApprovedEvent, fn)
}

// OnCallInvited adds a handler of call.invited: the bot is invited to a
// call, one going on or the call of a meeting it attends. It has 1
// minute to join. Package call joins by itself (call.Attend).
func (b *Bot) OnCallInvited(fn func(ctx context.Context, e *CallInvitedEvent) error) {
	on(b, EventCallInvited, decodeCallInvitedEvent, fn)
}

// OnCallConsentChanged adds a handler of call.consent_changed.
func (b *Bot) OnCallConsentChanged(fn func(ctx context.Context, e *CallConsentEvent) error) {
	on(b, EventCallConsentChanged, decodeCallConsentEvent, fn)
}

// OnCallBotRemoved adds a handler of call.bot_removed.
func (b *Bot) OnCallBotRemoved(fn func(ctx context.Context, e *CallBotRemovedEvent) error) {
	on(b, EventCallBotRemoved, decodeCallBotRemovedEvent, fn)
}

// OnCallEnded adds a handler of call.ended.
func (b *Bot) OnCallEnded(fn func(ctx context.Context, e *CallEndedEvent) error) {
	on(b, EventCallEnded, decodeCallEndedEvent, fn)
}

// OnCalendarEventCreated adds a handler of event.created.
func (b *Bot) OnCalendarEventCreated(fn func(ctx context.Context, e *CalendarEventEvent) error) {
	on(b, EventCalendarEventCreated, decodeCalendarEventEvent, fn)
}

// OnCalendarEventUpdated adds a handler of event.updated.
func (b *Bot) OnCalendarEventUpdated(fn func(ctx context.Context, e *CalendarEventEvent) error) {
	on(b, EventCalendarEventUpdated, decodeCalendarEventEvent, fn)
}

// OnCalendarEventInvited adds a handler of event.invited: the bot
// invited to a calendar event.
func (b *Bot) OnCalendarEventInvited(fn func(ctx context.Context, e *CalendarEventEvent) error) {
	on(b, EventCalendarEventInvited, decodeCalendarEventEvent, fn)
}

// OnFileCreated adds a handler of file.created.
func (b *Bot) OnFileCreated(fn func(ctx context.Context, e *FileEvent) error) {
	on(b, EventFileCreated, decodeFileEvent, fn)
}

// OnFileDeleted adds a handler of file.deleted.
func (b *Bot) OnFileDeleted(fn func(ctx context.Context, e *FileEvent) error) {
	on(b, EventFileDeleted, decodeFileEvent, fn)
}

// OnInstallationUpdated adds a handler of installation.updated: the
// installation's scopes or events changed. The SDK saves them in the
// store after the handlers.
func (b *Bot) OnInstallationUpdated(fn func(ctx context.Context, e *InstallationEvent) error) {
	on(b, EventInstallationUpdated, decodeInstallationEvent, fn)
}

// OnInstallationDeleted adds a handler of installation.deleted: the
// integration was removed from a workspace. The SDK deletes the
// installation from the store after the handlers.
func (b *Bot) OnInstallationDeleted(fn func(ctx context.Context, e *InstallationEvent) error) {
	on(b, EventInstallationDeleted, decodeInstallationEvent, fn)
}
