package integrations

import (
	"slices"
	"strings"
)

// Scope is what an integration may read or write: `<area>:read` or
// `<area>:write`. A write scope includes its read scope. Calls have a read
// scope only: bots listen.
type Scope string

// The scopes, a read and a write per area, but calls.
const (
	ScopeTasksRead      Scope = "tasks:read"
	ScopeTasksWrite     Scope = "tasks:write"
	ScopeChatsRead      Scope = "chats:read"
	ScopeChatsWrite     Scope = "chats:write"
	ScopePagesRead      Scope = "pages:read"
	ScopePagesWrite     Scope = "pages:write"
	ScopeCalendarsRead  Scope = "calendars:read"
	ScopeCalendarsWrite Scope = "calendars:write"
	ScopeFilesRead      Scope = "files:read"
	ScopeFilesWrite     Scope = "files:write"
	ScopeCallsRead      Scope = "calls:read"
)

// Scopes lists every scope, in the order they are shown.
var Scopes = []Scope{
	ScopeTasksRead, ScopeTasksWrite,
	ScopeChatsRead, ScopeChatsWrite,
	ScopePagesRead, ScopePagesWrite,
	ScopeCalendarsRead, ScopeCalendarsWrite,
	ScopeFilesRead, ScopeFilesWrite,
	ScopeCallsRead,
}

// Event is what an integration may receive.
type Event string

// The events. Each needs the read scope of its area, but
// EventBotMentioned (any read scope) and the installation events (none).
const (
	EventBotMentioned        Event = "bot.mentioned"
	EventTaskCreated         Event = "task.created"
	EventTaskUpdated         Event = "task.updated"
	EventTaskDeleted         Event = "task.deleted"
	EventTaskCommented       Event = "task.commented"
	EventTaskAssigned        Event = "task.assigned"
	EventMessageCreated      Event = "message.created"
	EventMessageUpdated      Event = "message.updated"
	EventMessageDeleted      Event = "message.deleted"
	EventMessageAction       Event = "message.action"
	EventFormOpened          Event = "form.opened"
	EventFormSubmitted       Event = "form.submitted"
	EventChatMemberAdded     Event = "chat.member_added"
	EventChatMemberRemoved   Event = "chat.member_removed"
	EventPageCreated         Event = "page.created"
	EventPageUpdated         Event = "page.updated"
	EventPageCommented       Event = "page.commented"
	EventPageApproved        Event = "page.approved"
	EventEventCreated        Event = "event.created"
	EventEventUpdated        Event = "event.updated"
	EventEventInvited        Event = "event.invited"
	EventFileCreated         Event = "file.created"
	EventFileDeleted         Event = "file.deleted"
	EventCallInvited         Event = "call.invited"
	EventCallConsentChanged  Event = "call.consent_changed"
	EventCallBotRemoved      Event = "call.bot_removed"
	EventCallEnded           Event = "call.ended"
	EventInstallationUpdated Event = "installation.updated"
	EventInstallationDeleted Event = "installation.deleted"
)

const (
	// eventAnyReadScope marks an event any read scope allows.
	eventAnyReadScope Scope = ""
	// eventNoScope marks an event every integration may get.
	eventNoScope Scope = "-"
)

const (
	scopeReadSuffix  = ":read"
	scopeWriteSuffix = ":write"
)

// eventScopes is the read scope each event needs.
var eventScopes = map[Event]Scope{
	EventBotMentioned:        eventAnyReadScope,
	EventTaskCreated:         ScopeTasksRead,
	EventTaskUpdated:         ScopeTasksRead,
	EventTaskDeleted:         ScopeTasksRead,
	EventTaskCommented:       ScopeTasksRead,
	EventTaskAssigned:        ScopeTasksRead,
	EventMessageCreated:      ScopeChatsRead,
	EventMessageUpdated:      ScopeChatsRead,
	EventMessageDeleted:      ScopeChatsRead,
	EventMessageAction:       ScopeChatsRead,
	EventFormOpened:          ScopeChatsRead,
	EventFormSubmitted:       ScopeChatsRead,
	EventChatMemberAdded:     ScopeChatsRead,
	EventChatMemberRemoved:   ScopeChatsRead,
	EventPageCreated:         ScopePagesRead,
	EventPageUpdated:         ScopePagesRead,
	EventPageCommented:       ScopePagesRead,
	EventPageApproved:        ScopePagesRead,
	EventEventCreated:        ScopeCalendarsRead,
	EventEventUpdated:        ScopeCalendarsRead,
	EventEventInvited:        ScopeCalendarsRead,
	EventFileCreated:         ScopeFilesRead,
	EventFileDeleted:         ScopeFilesRead,
	EventCallInvited:         ScopeCallsRead,
	EventCallConsentChanged:  ScopeCallsRead,
	EventCallBotRemoved:      ScopeCallsRead,
	EventCallEnded:           ScopeCallsRead,
	EventInstallationUpdated: eventNoScope,
	EventInstallationDeleted: eventNoScope,
}

// Events lists every event.
func Events() []Event {
	out := make([]Event, 0, len(eventScopes))
	for e := range eventScopes {
		out = append(out, e)
	}
	slices.Sort(out)
	return out
}

// Known tells whether the scope exists.
func (s Scope) Known() bool {
	return slices.Contains(Scopes, s)
}

// Read is the read scope of the scope's area.
func (s Scope) Read() Scope {
	area, _, _ := strings.Cut(string(s), ":")
	return Scope(area + scopeReadSuffix)
}

// Grants tells whether holding the scopes grants scope: it is one of
// them, or a read scope whose write scope is one of them.
func Grants(held []Scope, scope Scope) bool {
	if slices.Contains(held, scope) {
		return true
	}
	if area, ok := strings.CutSuffix(string(scope), scopeReadSuffix); ok {
		return slices.Contains(held, Scope(area+scopeWriteSuffix))
	}
	return false
}

// Known tells whether the event exists.
func (e Event) Known() bool {
	_, ok := eventScopes[e]
	return ok
}

// Allowed tells whether the scopes are enough to receive the event.
func (e Event) Allowed(held []Scope) bool {
	need, ok := eventScopes[e]
	switch {
	case !ok:
		return false
	case need == eventNoScope:
		return true
	case need == eventAnyReadScope:
		return slices.ContainsFunc(held, func(s Scope) bool { return s.Known() && Grants(held, s.Read()) })
	default:
		return Grants(held, need)
	}
}

// widens tells whether moving from the scopes and events `from` to `to`
// asks for anything new, which an admin must approve.
func widens(fromScopes, toScopes []Scope, fromEvents, toEvents []Event) bool {
	for _, s := range toScopes {
		if !Grants(fromScopes, s) {
			return true
		}
	}
	for _, e := range toEvents {
		if !slices.Contains(fromEvents, e) {
			return true
		}
	}
	return false
}
