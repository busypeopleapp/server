package realtime

import (
	"encoding/json"
	"fmt"
	"time"
)

// Frame types the server sends a member's socket (see the server's
// realtime package for their content).
const (
	FrameChatEvent                = "chat.event"
	FrameProjectEvent             = "project.event"
	FrameProjectGroupEvent        = "project_group.event"
	FrameProjectsAccessChanged    = "projects.access.changed"
	FrameProjectsFavoritesChanged = "projects.favorites.changed"
	FrameCalendarEvent            = "calendar.event"
	FrameDocumentEvent            = "document.event"
	FrameDocumentSteps            = "document.steps"
	FrameDocumentEditors          = "document.editors"
	FrameDocumentAwareness        = "document.awareness"
	FrameNotification             = "notification"
	FrameNotificationsRead        = "notifications.read"
	FrameUserUpdated              = "user.updated"
	FrameE2EEUpdated              = "e2ee.updated"
	FrameSessionsChanged          = "sessions.changed"
	FrameMemberUpdated            = "workspace.member.updated"
	FrameWorkspaceState           = "workspace.state"
	FrameMemberErased             = "workspace.member_erased"
	FrameWorkspaceEmoji           = "workspace.emoji"
	FrameIntegrationUpdated       = "workspace.integration.updated"
	FrameIntegrationDeleted       = "workspace.integration.deleted"
	FrameFormUpdated              = "form.updated"
	FrameGap                      = "realtime.gap"
	FrameReady                    = "realtime.ready"
	FramePresence                 = "presence"
	FrameTyping                   = "typing"
	FrameError                    = "error"
)

// Frame types a member's socket sends; the socket sends the chat,
// document and idle ones itself ([Socket.Watch], [Socket.JoinDocument],
// [Socket.SetIdle]).
const (
	FrameHeartbeat     = "presence.heartbeat"
	FrameIdle          = "presence.idle"
	FrameActive        = "presence.active"
	FrameChatWatch     = "chat.watch"
	FrameChatUnwatch   = "chat.unwatch"
	FrameDocumentJoin  = "document.join"
	FrameDocumentLeave = "document.leave"
)

// Presence statuses ([Presence.Status]).
const (
	StatusOnline  = "online"
	StatusAway    = "away"
	StatusDND     = "dnd"
	StatusOffline = "offline"
)

// Types of the project events about tasks ([ProjectEvent.Type]).
const (
	TaskCreated = "task.created"
	TaskUpdated = "task.updated"
	TaskDeleted = "task.deleted"
)

// ProjectEvent is a change of a project, its tasks, boards, statuses,
// milestones, labels, sprints or members: the content of a project.event
// frame. It carries identifiers only: read what changed through the API.
type ProjectEvent struct {
	// Type is the change, such as task.updated or board.deleted.
	Type string `json:"type"`
	// Project is the project's id.
	Project string `json:"project"`
	// Data identifies what changed: [ProjectEvent.Change] reads it.
	Data json.RawMessage `json:"data,omitempty"`
}

// ProjectChange identifies what a [ProjectEvent] is about; each field is
// set when the event names it.
type ProjectChange struct {
	// ID is the object's id: the task of a task.* event, the board of a
	// board.* one...
	ID string `json:"id,omitempty"`
	// ParentTask is a sub-task's parent task.
	ParentTask string `json:"parent_task,omitempty"`
	// User is the member of a member's change.
	User string `json:"user,omitempty"`
	// Sprint is the sprint's number.
	Sprint *int32 `json:"sprint,omitempty"`
}

// NotificationsRead tells the user marked notifications of the frame's
// workspace read, on any device: the content of a notifications.read
// frame.
type NotificationsRead struct {
	// IDs are the notifications marked read.
	IDs []string `json:"ids,omitempty"`
	// All tells all of the workspace's were, IDs being empty then.
	All bool `json:"all,omitempty"`
}

// Ready tells the catch-up of a connection is over: the content of a
// realtime.ready frame, which [Socket.OnReady] gets.
type Ready struct {
	// LastEventID is the cursor the server gave ([Socket.LastEventID]).
	LastEventID string `json:"last_event_id"`
	// Replayed is how many changes the server sent again.
	Replayed int `json:"replayed"`
	// Gap tells changes are missing, as the cursor was too old or too many
	// changes came since: reload what the app shows.
	Gap bool `json:"-"`
}

// Presence is a member's presence: the content of a presence frame, sent
// to the workspace's members each time it changes.
type Presence struct {
	User string `json:"user"`
	// Status is online, away, dnd (do not disturb) or offline.
	Status string `json:"status"`
	// LastSeen is when an offline user was last connected.
	LastSeen *time.Time `json:"last_seen,omitempty"`
	// Auto is an away the user did not choose: connected, but idle on
	// every device ([Socket.SetIdle]).
	Auto bool `json:"auto,omitempty"`
}

// DocumentEvent is a change of the documents tree, an access or a page's
// content: the content of a document.event frame. It carries identifiers
// only: reload what it names through the API.
type DocumentEvent struct {
	// Type is the change, such as document.renamed or version.created.
	Type string `json:"type"`
	// Data names the page or folder and the tree levels that changed.
	Data DocumentChange `json:"data"`
}

// DocumentChange is what a [DocumentEvent] names.
type DocumentChange struct {
	// Document is the page that changed.
	Document string `json:"document,omitempty"`
	// Folder is the folder that changed.
	Folder string `json:"folder,omitempty"`
	// Folders are the tree levels whose content changed.
	Folders []string `json:"folders,omitempty"`
	// Root tells the root level changed.
	Root bool `json:"root,omitempty"`
	// Reference is the change of an item pages reference (a task, a
	// project...), raw.
	Reference json.RawMessage `json:"reference,omitempty"`
}

// DocumentSteps tells a co-edited document has new steps, read through
// the API from the step version the client has: a document.steps frame.
type DocumentSteps struct {
	Document string `json:"document"`
	// Version is the step version reached.
	Version int32 `json:"version"`
	// ClientID is the editor that pushed them: the client's own when it
	// is.
	ClientID string `json:"client_id"`
}

// DocumentEditors are the members who have a document open: a
// document.editors frame, sent when someone joins or leaves.
type DocumentEditors struct {
	Document string   `json:"document"`
	Editors  []string `json:"editors"`
}

// DocumentAwareness is another editor's cursor and selection: a
// document.awareness frame.
type DocumentAwareness struct {
	Document string          `json:"document"`
	User     string          `json:"user"`
	ClientID string          `json:"client_id"`
	State    json.RawMessage `json:"state,omitempty"`
}

// ProjectEvent reads a project.event frame.
func (f Frame) ProjectEvent() (ProjectEvent, error) {
	var e ProjectEvent
	return e, f.decode(FrameProjectEvent, &e)
}

// Change reads what the event is about.
func (e ProjectEvent) Change() (ProjectChange, error) {
	var c ProjectChange
	if len(e.Data) == 0 {
		return c, nil
	}
	if err := json.Unmarshal(e.Data, &c); err != nil {
		return c, fmt.Errorf("failed to read the project event's data: %w", err)
	}
	return c, nil
}

// Presence reads a presence frame.
func (f Frame) Presence() (Presence, error) {
	var p Presence
	return p, f.decode(FramePresence, &p)
}

// NotificationsRead reads a notifications.read frame.
func (f Frame) NotificationsRead() (NotificationsRead, error) {
	var r NotificationsRead
	return r, f.decode(FrameNotificationsRead, &r)
}

// DocumentEvent reads a document.event frame.
func (f Frame) DocumentEvent() (DocumentEvent, error) {
	var e DocumentEvent
	return e, f.decode(FrameDocumentEvent, &e)
}

// DocumentSteps reads a document.steps frame.
func (f Frame) DocumentSteps() (DocumentSteps, error) {
	var s DocumentSteps
	return s, f.decode(FrameDocumentSteps, &s)
}

// DocumentEditors reads a document.editors frame.
func (f Frame) DocumentEditors() (DocumentEditors, error) {
	var e DocumentEditors
	return e, f.decode(FrameDocumentEditors, &e)
}

// DocumentAwareness reads a document.awareness frame.
func (f Frame) DocumentAwareness() (DocumentAwareness, error) {
	var a DocumentAwareness
	return a, f.decode(FrameDocumentAwareness, &a)
}

// decode reads the data of a frame of a type into v.
func (f Frame) decode(typ string, v any) error {
	if f.Type != typ {
		return fmt.Errorf("a %s frame is not a %s one", f.Type, typ)
	}
	if err := json.Unmarshal(f.Data, v); err != nil {
		return fmt.Errorf("failed to read the %s frame: %w", typ, err)
	}
	return nil
}
