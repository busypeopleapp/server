package integration

import (
	"encoding/json"
	"strings"
	"time"
)

// Member is a member of the workspace, a person or a bot, as the members
// routes give it. Only the fields an integration needs most are typed.
type Member struct {
	UserID string `json:"user_id"`
	// Kind is person or bot.
	Kind       string `json:"kind"`
	FirstName  string `json:"first_name,omitempty"`
	MiddleName string `json:"middle_name,omitempty"`
	LastName   string `json:"last_name,omitempty"`
	Nickname   string `json:"nickname,omitempty"`
	// Removed tells the member left the workspace.
	Removed bool `json:"removed"`
	// TimeZone is the time zone of the member's profile (an IANA name);
	// nil when they never set one. EffectiveTimeZone is the one to use.
	TimeZone *string `json:"time_zone"`
	// EffectiveLocale is the language to write to the member in, such as
	// fr_FR: theirs, else the workspace's default, else en_US. It is empty
	// from a server too old to send it: write in English then.
	EffectiveLocale string `json:"effective_locale,omitempty"`
	// EffectiveTimeZone is the time zone to give the member times in, an
	// IANA name such as Europe/Paris: theirs, else the workspace's, else
	// UTC. It is empty from a server too old to send it: use TimeZone then,
	// else UTC.
	EffectiveTimeZone string  `json:"effective_time_zone,omitempty"`
	Position          *string `json:"position"`
	// Bot is the integration behind a bot; nil for a person.
	Bot *MemberBot `json:"bot,omitempty"`
	// Name is how to call the member: their first and last names, else
	// their nickname, else a bot's handle. Not part of the API's answer:
	// the SDK sets it.
	Name string `json:"-"`
}

// MemberBot is the integration behind a bot member.
type MemberBot struct {
	Integration string `json:"integration"`
	// Handle is how people mention the bot, without the @.
	Handle  string `json:"handle"`
	Removed bool   `json:"removed"`
}

// UnmarshalJSON reads a member and sets its Name.
func (m *Member) UnmarshalJSON(b []byte) error {
	type plain Member
	if err := json.Unmarshal(b, (*plain)(m)); err != nil {
		return err //nolint:wrapcheck // the decoder's error, as is
	}
	m.Name = m.displayName()
	return nil
}

// Task is a task, as the task events and the REST API give it.
type Task struct {
	ID         string     `json:"id"`
	Number     int64      `json:"number"`
	Project    string     `json:"project"`
	ParentTask string     `json:"parent_task,omitempty"`
	Name       string     `json:"name"`
	Assignee   string     `json:"assignee,omitempty"`
	Status     string     `json:"status,omitempty"`
	Milestone  string     `json:"milestone,omitempty"`
	Sprint     *int32     `json:"sprint,omitempty"`
	DueDate    *time.Time `json:"due_date,omitempty"`
	// CompletedAt is when the task was done: completed, or closed when
	// Closed (done without being completed).
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Closed      bool       `json:"closed,omitempty"`
	ArchivedAt  *time.Time `json:"archived_at,omitempty"`
	CreatedBy   string     `json:"created_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	// DescriptionDocument is the document of its description, for
	// [Client.SavePage] (pages:write). The REST API gives it, and Labels;
	// the events do not: read the task with [Client.GetTask].
	DescriptionDocument string  `json:"description_document,omitempty"`
	Labels              []Label `json:"labels,omitempty"`
}

// TaskRef is a task deleted: its id and project.
type TaskRef struct {
	ID      string `json:"id"`
	Project string `json:"project"`
}

// Message is a chat message, as the message events and the REST API give
// it. Only the fields an integration needs most are typed.
type Message struct {
	ID   string `json:"id"`
	Chat string `json:"chat"`
	// Author is empty for system messages.
	Author string `json:"author,omitempty"`
	// Kind is text, system, call or poll.
	Kind string `json:"kind"`
	// Body is the text in light Markdown, mentions written <@user id>.
	Body     string   `json:"body,omitempty"`
	Mentions []string `json:"mentions,omitempty"`
	// ThreadRoot is the thread the message replies in.
	ThreadRoot string `json:"thread_root,omitempty"`
	// ReplyTo is the message it quotes.
	ReplyTo   string     `json:"reply_to,omitempty"`
	EditedAt  *time.Time `json:"edited_at,omitempty"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	// Files are the files under the text, in their order.
	Files []MessageFile `json:"files,omitempty"`
	// Payload is what the message carries besides its text; nil for most.
	Payload *MessagePayload `json:"payload,omitempty"`
}

// MessageFile is a file of a message.
type MessageFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	// Size is in bytes.
	Size int64 `json:"size"`
	// Width and Height are those of an image, in pixels; 0 when unknown.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// MessagePayload is what a message carries besides its text. Only the
// fields an integration needs most are typed.
type MessagePayload struct {
	Actions []Action `json:"actions,omitempty"`
	// Dimmed is a message of a bot shown greyed.
	Dimmed bool `json:"dimmed,omitempty"`
}

// Actions are the buttons under a message of a bot.
func (m *Message) Actions() []Action {
	if m.Payload == nil {
		return nil
	}
	return m.Payload.Actions
}

// Dimmed tells whether a message of a bot is shown greyed
// ([MessageEdit.Dimmed]).
func (m *Message) Dimmed() bool {
	return m.Payload != nil && m.Payload.Dimmed
}

// Chat is a channel, a topic, a group or a direct chat. Only the fields
// an integration needs most are typed.
type Chat struct {
	ID string `json:"id"`
	// Kind is direct, group, channel or topic.
	Kind string `json:"kind"`
	// Visibility is public, closed or private.
	Visibility string `json:"visibility"`
	// State is open, closed (read-only) or archived.
	State string `json:"state"`
	// Name is empty for a direct chat.
	Name        string    `json:"name,omitempty"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Page is a page (document), as the page events and routes give it.
type Page struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Folder    string     `json:"folder,omitempty"`
	Project   string     `json:"project,omitempty"`
	CreatedBy string     `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	TrashedAt *time.Time `json:"trashed_at,omitempty"`
	// Version is the version a content change saved.
	Version *int32 `json:"version,omitempty"`
}

// CalendarEvent is a calendar event, as the calendar events give it.
type CalendarEvent struct {
	ID          string    `json:"id"`
	Calendar    string    `json:"calendar"`
	Parent      string    `json:"parent,omitempty"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Location    string    `json:"location,omitempty"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	AllDay      bool      `json:"all_day"`
	TimeZone    string    `json:"time_zone"`
	Busy        bool      `json:"busy"`
	Status      string    `json:"status"`
	Recurrence  string    `json:"recurrence,omitempty"`
	CreatedBy   string    `json:"created_by,omitempty"`
	// Attendees are user ids.
	Attendees []string  `json:"attendees,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// File is a file of the workspace's library, as the file events give it.
type File struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	MimeType  string    `json:"mime_type"`
	SizeBytes int64     `json:"size_bytes"`
	Uploader  string    `json:"uploader"`
	CreatedAt time.Time `json:"created_at"`
}

// InstallationObject is the installation, as the installation events
// give it: the scopes and events it now holds.
type InstallationObject struct {
	ID     string      `json:"id"`
	Bot    string      `json:"bot"`
	Scopes []Scope     `json:"scopes"`
	Events []EventType `json:"events"`
}

// Comment is a comment on a task or a page.
type Comment struct {
	ID     string `json:"id"`
	Author string `json:"author"`
	// Content is the comment as a ProseMirror document.
	Content   json.RawMessage `json:"content"`
	CreatedAt time.Time       `json:"created_at"`
}

// Thread is a comment thread opened on a task or a page.
type Thread struct {
	ID string `json:"id"`
	// Comments are its comments, oldest first.
	Comments []Comment `json:"comments"`
}

// displayName is the member's first and last names, else their
// nickname, else a bot's handle.
func (m *Member) displayName() string {
	if n := strings.TrimSpace(strings.TrimSpace(m.FirstName) + " " + strings.TrimSpace(m.LastName)); n != "" {
		return n
	}
	if n := strings.TrimSpace(m.Nickname); n != "" {
		return n
	}
	if m.Bot != nil {
		return m.Bot.Handle
	}
	return ""
}
