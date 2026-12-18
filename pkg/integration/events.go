package integration

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Kinds of actors.
const (
	// ActorPerson is a member.
	ActorPerson = "person"
	// ActorBot is a bot.
	ActorBot = "bot"
)

// Event is an event as the server sends it, by webhook or over the
// WebSocket. Object holds what changed, raw: the typed events ([Mention],
// [TaskEvent]...) decode it, and an event of a type the SDK does not know
// yet can be read from it ([Bot.On]).
type Event struct {
	// ID is the event's id (UUIDv7): the same on each delivery attempt,
	// increasing with each event of the installation.
	ID   string    `json:"id"`
	Type EventType `json:"type"`
	// Time is when the change was made.
	Time time.Time `json:"time"`
	// Integration is the installation's id.
	Integration string `json:"integration"`
	Workspace   string `json:"workspace"`
	// Actor made the change; nil for the system.
	Actor *Actor `json:"actor"`
	// Object is what changed, as JSON.
	Object json.RawMessage `json:"object"`
	// Changes names what an update changed (task.updated, page.updated).
	Changes []string `json:"changes,omitempty"`

	client *Client
}

// Actor is who made a change: a member (person) or a bot.
type Actor struct {
	ID string `json:"id"`
	// Kind is [ActorPerson] or [ActorBot].
	Kind string `json:"kind"`
}

// TaskEvent is task.created, task.updated or task.assigned.
type TaskEvent struct {
	*Event

	Task Task
}

// TaskDeletedEvent is task.deleted.
type TaskDeletedEvent struct {
	*Event

	Task TaskRef
}

// TaskCommentedEvent is task.commented: a comment on a task, in Thread
// (read it through the API).
type TaskCommentedEvent struct {
	*Event

	Task Task
	// Thread is the thread the comment is in; empty when unknown.
	Thread string
}

// MessageEvent is message.created, message.updated or message.deleted.
type MessageEvent struct {
	*Event

	Message Message
}

// ChatMembersEvent is chat.member_added or chat.member_removed.
type ChatMembersEvent struct {
	*Event

	Chat string
	// Users are the members who joined or left.
	Users []string
}

// PageEvent is page.created or page.updated.
type PageEvent struct {
	*Event

	Page Page
}

// PageCommentedEvent is page.commented: a comment on a page.
type PageCommentedEvent struct {
	*Event

	Page    Page
	Thread  string
	Comment string
}

// CalendarEventEvent is event.created, event.updated or event.invited.
type CalendarEventEvent struct {
	*Event

	CalendarEvent CalendarEvent
}

// FileEvent is file.created or file.deleted.
type FileEvent struct {
	*Event

	File File
}

// InstallationEvent is installation.updated or installation.deleted.
type InstallationEvent struct {
	*Event

	Installation InstallationObject
}

// Client is the REST client of the event's installation, to answer it.
func (e *Event) Client() *Client {
	return e.client
}

// Decode decodes the event's object into v.
func (e *Event) Decode(v any) error {
	if err := json.Unmarshal(e.Object, v); err != nil {
		return fmt.Errorf("failed to decode the object of %s event %s: %w", e.Type, e.ID, err)
	}
	return nil
}

// decodeEvent reads an event.
func decodeEvent(b []byte) (*Event, error) {
	e := &Event{}
	if err := json.Unmarshal(b, e); err != nil {
		return nil, fmt.Errorf("failed to decode an event: %w", err)
	}
	if e.ID == "" || e.Type == "" || e.Integration == "" {
		return nil, fmt.Errorf("failed to decode an event: %w", errIncompleteEvent)
	}
	return e, nil
}

// errIncompleteEvent is an event without its id, type or installation.
var errIncompleteEvent = errors.New("the event has no id, type or integration")

// decodeTaskEvent reads a task event.
func decodeTaskEvent(e *Event) (*TaskEvent, error) {
	t := &TaskEvent{Event: e}
	return t, e.Decode(&t.Task)
}

// decodeTaskDeletedEvent reads a task.deleted event.
func decodeTaskDeletedEvent(e *Event) (*TaskDeletedEvent, error) {
	t := &TaskDeletedEvent{Event: e}
	return t, e.Decode(&t.Task)
}

// decodeTaskCommentedEvent reads a task.commented event.
func decodeTaskCommentedEvent(e *Event) (*TaskCommentedEvent, error) {
	var o struct {
		Task   Task   `json:"task"`
		Thread string `json:"thread"`
	}
	err := e.Decode(&o)
	return &TaskCommentedEvent{Event: e, Task: o.Task, Thread: o.Thread}, err
}

// decodeMessageEvent reads a message event.
func decodeMessageEvent(e *Event) (*MessageEvent, error) {
	t := &MessageEvent{Event: e}
	return t, e.Decode(&t.Message)
}

// decodeChatMembersEvent reads a chat members event.
func decodeChatMembersEvent(e *Event) (*ChatMembersEvent, error) {
	var o struct {
		Chat  string   `json:"chat"`
		Users []string `json:"users"`
	}
	err := e.Decode(&o)
	return &ChatMembersEvent{Event: e, Chat: o.Chat, Users: o.Users}, err
}

// decodePageEvent reads a page event.
func decodePageEvent(e *Event) (*PageEvent, error) {
	t := &PageEvent{Event: e}
	return t, e.Decode(&t.Page)
}

// decodePageCommentedEvent reads a page.commented event.
func decodePageCommentedEvent(e *Event) (*PageCommentedEvent, error) {
	var o struct {
		Page    Page   `json:"page"`
		Thread  string `json:"thread"`
		Comment string `json:"comment"`
	}
	err := e.Decode(&o)
	return &PageCommentedEvent{Event: e, Page: o.Page, Thread: o.Thread, Comment: o.Comment}, err
}

// decodeCalendarEventEvent reads a calendar event's event.
func decodeCalendarEventEvent(e *Event) (*CalendarEventEvent, error) {
	t := &CalendarEventEvent{Event: e}
	return t, e.Decode(&t.CalendarEvent)
}

// decodeFileEvent reads a file event.
func decodeFileEvent(e *Event) (*FileEvent, error) {
	t := &FileEvent{Event: e}
	return t, e.Decode(&t.File)
}

// decodeInstallationEvent reads an installation event.
func decodeInstallationEvent(e *Event) (*InstallationEvent, error) {
	t := &InstallationEvent{Event: e}
	return t, e.Decode(&t.Installation)
}
