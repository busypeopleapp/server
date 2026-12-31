package integrations

import (
	"encoding/json"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// Kinds of actors.
const (
	ActorPerson = "person"
	ActorBot    = "bot"
)

// Payload is an event as an integration receives it: the body of its
// webhook, and what the WebSocket carries. See README.md for each
// event's object.
type Payload struct {
	// ID is the event's id (UUIDv7): the same on each delivery attempt,
	// increasing with each event of the integration.
	ID   types.IDV7 `json:"id"`
	Type Event      `json:"type"`
	// Time is when the change was made.
	Time        time.Time  `json:"time"`
	Integration types.IDV7 `json:"integration"`
	Workspace   types.IDV7 `json:"workspace"`
	// Actor made the change; nil for the system.
	Actor *Actor `json:"actor"`
	// Object is what changed.
	Object json.RawMessage `json:"object"`
	// Changes names what an update changed (task.updated, page.updated).
	Changes []string `json:"changes,omitempty"`
}

// Actor is who made a change: a member (person) or a bot.
type Actor struct {
	ID   types.IDV7 `json:"id"`
	Kind string     `json:"kind"`
}

// TaskObject is a task, as task.* events carry it; the names of the REST
// API's task output.
type TaskObject struct {
	ID          types.IDV7     `json:"id"`
	Number      int64          `json:"number"`
	Project     types.IDV7     `json:"project"`
	ParentTask  types.NullIDV7 `json:"parent_task,omitzero"`
	Name        string         `json:"name"`
	Assignee    types.NullIDV7 `json:"assignee,omitzero"`
	Status      types.NullIDV7 `json:"status,omitzero"`
	Milestone   types.NullIDV7 `json:"milestone,omitzero"`
	Sprint      *int32         `json:"sprint,omitempty"`
	DueDate     *time.Time     `json:"due_date,omitempty"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	Closed      bool           `json:"closed,omitempty"`
	ArchivedAt  *time.Time     `json:"archived_at,omitempty"`
	CreatedBy   types.NullIDV7 `json:"created_by,omitzero"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// TaskRefObject is a task deleted: its id and project.
type TaskRefObject struct {
	ID      types.IDV7 `json:"id"`
	Project types.IDV7 `json:"project"`
}

// TaskCommentObject is a comment on a task: the task, and the comment
// thread the comment opened (read through the API).
type TaskCommentObject struct {
	Task   TaskObject  `json:"task"`
	Thread *types.IDV7 `json:"thread,omitempty"`
}

// ChatMembersObject is the members added to or removed from a chat.
type ChatMembersObject struct {
	Chat  types.IDV7   `json:"chat"`
	Users []types.IDV7 `json:"users"`
}

// MessageActionObject is an action of the bot's message that someone used:
// its key, and the message, as message.* events carry it, with its chat.
// Who used it is the event's actor.
type MessageActionObject struct {
	Key     string     `json:"key"`
	Chat    types.IDV7 `json:"chat"`
	Message any        `json:"message"`
}

// FormObject is a form of the bot that someone opened or submitted. Who did
// is the event's actor.
type FormObject struct {
	// Form is its id, to answer it, and Submission the number to answer: 0
	// when it was opened.
	Form       types.IDV7 `json:"form"`
	Submission int32      `json:"submission"`
	// Key is the button's, in Message of Chat.
	Key     string     `json:"key"`
	Chat    types.IDV7 `json:"chat"`
	Message types.IDV7 `json:"message"`
	// Locale and TimeZone are the person's.
	Locale   string `json:"locale"`
	TimeZone string `json:"time_zone"`
	// Button is the one pressed, and Values what the person filled in, by
	// input, without what is empty or hidden.
	Button string         `json:"button,omitempty"`
	Values map[string]any `json:"values,omitempty"`
	// Context is what the integration put in the form submitted.
	Context string `json:"context,omitempty"`
	// ViaApp is the AI app that submitted for the person.
	ViaApp *viaapp.Mark `json:"via_app,omitempty"`
}

// PagesFolder is what the folder of an integration's pages follows.
type PagesFolder struct {
	Workspace   types.IDV7
	Integration types.IDV7
	Bot         types.IDV7
	Name        string
	// Writes tells the integration writes pages: it gets a folder, which it
	// keeps when it no longer does.
	Writes bool
}

// PageObject is a page, as page.* events carry it.
type PageObject struct {
	ID        types.IDV7     `json:"id"`
	Name      string         `json:"name"`
	Folder    types.NullIDV7 `json:"folder,omitzero"`
	Project   types.NullIDV7 `json:"project,omitzero"`
	CreatedBy types.NullIDV7 `json:"created_by,omitzero"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	TrashedAt *time.Time     `json:"trashed_at,omitempty"`
	// Version is the version a content change saved.
	Version *int32 `json:"version,omitempty"`
}

// PageCommentObject is a comment on a page: the page, the thread and the
// comment (read through the API).
type PageCommentObject struct {
	Page    PageObject `json:"page"`
	Thread  types.IDV7 `json:"thread"`
	Comment types.IDV7 `json:"comment"`
}

// PageApprovalObject is the approval of a page: the page, the version
// approved, and who did, a member (User) or a guest from outside the
// workspace.
type PageApprovalObject struct {
	Page     PageObject      `json:"page"`
	Approval json.RawMessage `json:"approval"`
}

// CalendarEventObject is a calendar event, as event.* events carry it.
type CalendarEventObject struct {
	ID          types.IDV7   `json:"id"`
	Calendar    types.IDV7   `json:"calendar"`
	Parent      *types.IDV7  `json:"parent,omitempty"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitempty"`
	Location    string       `json:"location,omitempty"`
	Start       time.Time    `json:"start"`
	End         time.Time    `json:"end"`
	AllDay      bool         `json:"all_day"`
	TimeZone    string       `json:"time_zone"`
	Busy        bool         `json:"busy"`
	Status      string       `json:"status"`
	Recurrence  string       `json:"recurrence,omitempty"`
	CreatedBy   *types.IDV7  `json:"created_by,omitempty"`
	Attendees   []types.IDV7 `json:"attendees,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// MentionObject is a mention of the bot, as bot.mentioned carries it:
// the content, where it is, and what the integration needs to answer
// through the API. See README.md.
type MentionObject struct {
	// Where is `message`, `task_comment` or `page_comment`.
	Where string `json:"where"`
	// Text is the content in Markdown, member mentions written
	// `<@user id>`.
	Text string `json:"text"`
	// Mentions are the members it mentions, the bot among them.
	Mentions []types.IDV7 `json:"mentions"`
	// Author wrote it; null once their account is gone.
	Author *types.IDV7 `json:"author"`
	// Chat, ThreadRoot (the thread to answer in) and Message, for a
	// message.
	Chat       *types.IDV7     `json:"chat,omitempty"`
	ThreadRoot *types.IDV7     `json:"thread_root,omitempty"`
	Message    json.RawMessage `json:"message,omitempty"`
	// Project and Task, for a comment on a task; Page for one on a page.
	Project *types.IDV7 `json:"project,omitempty"`
	Task    *TaskObject `json:"task,omitempty"`
	Page    *PageObject `json:"page,omitempty"`
	// Thread and Comment, for a comment.
	Thread  *types.IDV7 `json:"thread,omitempty"`
	Comment *types.IDV7 `json:"comment,omitempty"`
}

// InstallationObject is the integration itself, as installation.* events
// carry it: the scopes and events it now holds.
type InstallationObject struct {
	ID     types.IDV7 `json:"id"`
	Bot    types.IDV7 `json:"bot"`
	Scopes []Scope    `json:"scopes"`
	Events []Event    `json:"events"`
}

// mentionSource is the data of a bot.mentioned change, as
// integrationevents.Mention encodes it.
type mentionSource struct {
	Where      string          `json:"where"`
	Text       string          `json:"text"`
	Mentions   []types.IDV7    `json:"mentions"`
	Author     *types.IDV7     `json:"author"`
	ThreadRoot *types.IDV7     `json:"thread_root"`
	Message    json.RawMessage `json:"message"`
	Thread     *types.IDV7     `json:"thread"`
	Comment    *types.IDV7     `json:"comment"`
}

// taskObject reads a task row.
func taskObject(r *repository.SelectIntegrationTaskRow) TaskObject {
	return TaskObject{
		ID:          r.ID,
		Number:      r.Number,
		Project:     r.Project,
		ParentTask:  r.ParentTask,
		Name:        r.Name,
		Assignee:    r.Assignee,
		Status:      r.Status,
		Milestone:   r.Milestone,
		Sprint:      db.ToInt4PTR(r.Sprint),
		DueDate:     db.ToTimePTR(r.DueDate),
		CompletedAt: db.ToTimePTR(r.CompletedAt),
		Closed:      r.Closed,
		ArchivedAt:  db.ToTimePTR(r.ArchivedAt),
		CreatedBy:   r.CreatedBy,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

// installationObject is an integration as installation.* events carry
// it.
func installationObject(in Integration) InstallationObject {
	return InstallationObject{
		ID:     in.ID,
		Bot:    in.Bot,
		Scopes: nonNil(in.Manifest.Scopes),
		Events: nonNil(in.Manifest.Events),
	}
}

// nonNil is a slice, empty rather than nil.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
