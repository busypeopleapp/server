package mcp

import (
	"context"
	"errors"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

// CreateReminderInput is a new reminder of the user.
type CreateReminderInput struct {
	Note     string `json:"note,omitempty"      jsonschema:"what to remind of, 1000 characters at most; required without a channel, refused for an end-to-end encrypted private conversation"`
	Date     string `json:"date"                jsonschema:"the day, YYYY-MM-DD"`
	Time     string `json:"time,omitempty"      jsonschema:"the time of day, HH:MM on 24 hours (09:30); 09:00 when empty"`
	TimeZone string `json:"time_zone,omitempty" jsonschema:"an IANA time zone like Europe/Paris; the user's by default"`
	Channel  string `json:"channel,omitempty"   jsonschema:"the id of a conversation it is about, which the user reads"`
	Message  string `json:"message,omitempty"   jsonschema:"the id of a message of that conversation it is about, with channel"`
}

// ListRemindersInput filters the user's reminders.
type ListRemindersInput struct {
	State  string `json:"state,omitempty"  jsonschema:"upcoming (not due yet, soonest first), overdue (due, neither done nor turned off, oldest first), done (latest first), sent, or disabled (turned off before it was sent); every reminder when empty"`
	Limit  int    `json:"limit,omitempty"  jsonschema:"how many reminders to return, 20 by default, 100 at most"`
	Offset int    `json:"offset,omitempty" jsonschema:"how many reminders to skip, for the next page"`
}

// ListRemindersOutput is a page of reminders, by when they are due.
type ListRemindersOutput struct {
	Reminders []Reminder `json:"reminders"`
	Total     int64      `json:"total"     jsonschema:"how many reminders match, all pages included"`
}

// UpdateReminderInput marks a reminder done, or turns it off.
type UpdateReminderInput struct {
	Reminder string `json:"reminder"           jsonschema:"the reminder id"`
	Done     *bool  `json:"done,omitempty"     jsonschema:"mark it done, or not done; not for a to-do's reminder, done when its to-do is"`
	Disabled *bool  `json:"disabled,omitempty" jsonschema:"turn it off, so that it is not sent, or back on; only before it is sent"`
}

// Reminder is a reminder of the user.
type Reminder struct {
	ID           string     `json:"id"`
	Note         string     `json:"note,omitempty"          jsonschema:"what it reminds of"`
	Source       string     `json:"source"                  jsonschema:"note (set alone), chat (set from a conversation), mention (a date of a page) or todo (the date of a to-do of a page)"`
	Date         string     `json:"date"                    jsonschema:"its day, YYYY-MM-DD"`
	Time         string     `json:"time,omitempty"          jsonschema:"its time of day, HH:MM; absent when it has none: it is sent at 09:00"`
	TimeZone     string     `json:"time_zone,omitempty"     jsonschema:"its time zone; absent for the user's"`
	DueAt        time.Time  `json:"due_at"                  jsonschema:"when it is, or was, sent"`
	Done         bool       `json:"done"`
	SentAt       *time.Time `json:"sent_at,omitempty"`
	DisabledAt   *time.Time `json:"disabled_at,omitempty"   jsonschema:"when it was turned off; absent when it is on"`
	SetBy        *UserRef   `json:"set_by,omitempty"        jsonschema:"the other member who set it for the user; absent when the user did"`
	Document     string     `json:"document,omitempty"      jsonschema:"the id of the page it comes from"`
	DocumentName string     `json:"document_name,omitempty"`
	Channel      string     `json:"channel,omitempty"       jsonschema:"the id of the conversation it is about"`
	ChannelName  string     `json:"channel_name,omitempty"  jsonschema:"absent for a private conversation"`
	Message      string     `json:"message,omitempty"       jsonschema:"the id of the message it is about"`
}

// registerReminderTools adds the tools on the user's reminders.
func (h *Handler) registerReminderTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "list_reminders",
		title: "List reminders",
		description: "Lists the user's own reminders by when they are due: those set alone or from a conversation, " +
			"and those of the dates and to-dos of pages. Ask for a state: upcoming, overdue, done, sent or disabled.",
	}, h.listReminders)
	addTool(h, full, read, toolSpec{
		name:  "create_reminder",
		title: "Set a reminder",
		description: "Sets a reminder for the user: BusyPeople notifies them, and only them, of a note on a day, at a " +
			"time. Use it for \"remind me to...\". It takes no time in a calendar and nobody else sees it: for a " +
			"meeting or time to block, use create_event; for work to follow in a project, use create_task. It may " +
			"be about a conversation, or one of its messages. Work out the date from the user's time zone (whoami).",
		write: true,
	}, h.createReminder)
	addTool(h, full, read, toolSpec{
		name:  "update_reminder",
		title: "Update a reminder",
		description: "Marks a reminder of the user done or not, or turns it off or back on before it is sent: give " +
			"done or disabled. A reminder is not deleted, and its date and note do not change: to move one, turn " +
			"it off and set another.",
		write: true,
	}, h.updateReminder)
}

func (h *Handler) listReminders(
	ctx context.Context,
	c *Caller,
	in ListRemindersInput,
) (ListRemindersOutput, *oauth.Target, error) {
	params := documents.ListRemindersParams{
		Workspace: c.Workspace.ID(), Viewer: viewer(c), State: documents.ReminderState(in.State),
	}
	switch params.State {
	case "", documents.ReminderUpcoming, documents.ReminderOverdue, documents.ReminderStateDone,
		documents.ReminderSent, documents.ReminderDisabled:
	default:
		return ListRemindersOutput{}, nil, Invalid("state is upcoming, overdue, done, sent or disabled")
	}
	params.Limit, params.Offset = page(in.Limit, in.Offset)
	list, total, err := h.documents.ListReminders(ctx, params)
	if err != nil {
		return ListRemindersOutput{}, nil, reminderError(err)
	}
	w := h.newReminderWriter(ctx, c)
	out := ListRemindersOutput{Reminders: make([]Reminder, 0, len(list)), Total: total}
	for _, r := range list {
		out.Reminders = append(out.Reminders, w.out(ctx, r))
	}
	return out, nil, nil
}

func (h *Handler) createReminder(
	ctx context.Context,
	c *Caller,
	in CreateReminderInput,
) (Reminder, *oauth.Target, error) {
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(in.Date))
	if err != nil {
		return Reminder{}, nil, Invalid("date is not a day like 2026-03-01: %q", in.Date)
	}
	params := documents.CreateReminderParams{
		Workspace: c.Workspace.ID(),
		User:      c.User.ID(),
		CreatedBy: c.User.ID(),
		Note: strings.TrimSpace(
			in.Note,
		),
		Date: day,
		Time: strings.TrimSpace(in.Time),
		Zone: strings.TrimSpace(in.TimeZone),
	}
	if err = h.reminderChat(ctx, c, in, &params); err != nil {
		return Reminder{}, nil, err
	}
	r, err := h.documents.CreateReminder(ctx, params)
	if err != nil {
		return Reminder{}, nil, reminderError(err)
	}
	return h.newReminderWriter(ctx, c).out(ctx, r), reminderTarget(r), nil
}

func (h *Handler) updateReminder(
	ctx context.Context,
	c *Caller,
	in UpdateReminderInput,
) (Reminder, *oauth.Target, error) {
	id, err := parseID("reminder", in.Reminder)
	if err != nil {
		return Reminder{}, nil, err
	}
	var r documents.Reminder
	switch {
	// Each is its own transaction: both at once could apply one alone.
	case (in.Done == nil) == (in.Disabled == nil):
		return Reminder{}, nil, Invalid("give done or disabled, one at a time")
	case in.Done != nil:
		r, err = h.documents.SetReminderDone(ctx, c.Workspace.ID(), c.User.ID(), id, *in.Done)
	default:
		r, err = h.documents.SetReminderDisabled(ctx, c.Workspace.ID(), c.User.ID(), id, *in.Disabled)
	}
	if err != nil {
		return Reminder{}, nil, reminderError(err)
	}
	return h.newReminderWriter(ctx, c).out(ctx, r), reminderTarget(r), nil
}

// reminderChat reads the conversation and the message a reminder is about
// into `params`, checking the user reads it and the message is of it. A
// private one is accepted, as nothing of it is read: its reminder takes no
// note.
func (h *Handler) reminderChat(
	ctx context.Context,
	c *Caller,
	in CreateReminderInput,
	params *documents.CreateReminderParams,
) error {
	chat, err := parseOptionalID("channel", in.Channel)
	if err != nil {
		return err
	}
	message, err := parseOptionalID("message", in.Message)
	if err != nil {
		return err
	}
	if chat == nil {
		if message != nil {
			return Invalid("a message needs its channel")
		}
		return nil
	}
	var ch chats.ChatWithMember
	if message == nil {
		ch, err = h.chats.RequireReader(ctx, c.Workspace.ID(), *chat, chatActor(c))
	} else {
		_, ch, err = h.chats.Quote(ctx, c.Workspace.ID(), *message, chatActor(c))
		if errors.Is(err, chats.ErrNoSuchMessage) || err == nil && ch.ID != *chat {
			return Invalid("no such message in this conversation")
		}
	}
	if err != nil {
		return chatError(err)
	}
	params.Chat, params.Message = types.NewNullIDV7FromIDV7(chat), types.NewNullIDV7FromIDV7(message)
	params.Private = ch.Visibility == repository.ChatVisibilityPrivate
	return nil
}

// reminderWriter writes reminders for a tool call, each conversation
// looked up once.
type reminderWriter struct {
	h      *Handler
	c      *Caller
	people *people
	// private tells which conversations are private, or cannot be read.
	private map[types.IDV7]bool
}

func (h *Handler) newReminderWriter(ctx context.Context, c *Caller) *reminderWriter {
	return &reminderWriter{h: h, c: c, people: h.newPeople(ctx, c), private: map[types.IDV7]bool{}}
}

// out writes a reminder.
func (w *reminderWriter) out(ctx context.Context, r documents.Reminder) Reminder {
	out := Reminder{
		ID: r.ID.String(), Note: r.Note, Source: string(r.Source),
		Date: r.Date.Format(time.DateOnly), Time: r.Time, TimeZone: r.Zone, DueAt: r.DueAt,
		Done: r.Done, SentAt: r.SentAt, DisabledAt: r.DisabledAt,
		Document: nullID(r.Document), DocumentName: r.DocumentName,
		Channel: nullID(r.Chat), Message: nullID(r.Message),
	}
	if r.CreatedBy.Valid && r.CreatedBy.IDV7 != w.c.User.ID() {
		out.SetBy = w.people.refNull(ctx, r.CreatedBy)
	}
	if r.Chat.Valid && !w.isPrivate(ctx, r.Chat.IDV7) {
		out.ChannelName = r.ChatName
	}
	return out
}

// isPrivate tells whether a conversation is private, so that its name is
// left out as by list_channels: true too when it cannot be read.
func (w *reminderWriter) isPrivate(ctx context.Context, chat types.IDV7) bool {
	if private, ok := w.private[chat]; ok {
		return private
	}
	ch, err := w.h.chats.RequireReader(ctx, w.c.Workspace.ID(), chat, chatActor(w.c))
	private := err != nil || ch.Visibility == repository.ChatVisibilityPrivate
	w.private[chat] = private
	return private
}

// reminderTarget is a reminder, for the call history: without its note,
// which is the user's own.
func reminderTarget(r documents.Reminder) *oauth.Target {
	return &oauth.Target{Type: "reminder", ID: r.ID.String()}
}

// reminderError tells the app why a reminder call failed, or keeps an
// unexpected error to log.
func reminderError(err error) error {
	switch {
	case errors.Is(err, documents.ErrNoSuchReminder):
		return Invalid("no such reminder of the user")
	case errors.Is(err, documents.ErrReminderSent):
		return Invalid("the reminder was already sent: mark it done instead")
	case errors.Is(err, documents.ErrTodoReminder):
		return Invalid("a to-do's reminder is done as its to-do is: check it in its page, or complete its task")
	case errors.Is(err, documents.ErrNoteRequired):
		return Invalid("give a note, or the conversation it is about")
	case errors.Is(err, documents.ErrPrivateNote):
		return Invalid("private conversations are end-to-end encrypted: their reminders take no note")
	case errors.Is(err, documents.ErrInvalidReminder):
		return Invalid("invalid reminder: a time is HH:MM (09:30), a time zone is like Europe/Paris, and a note has "+
			"%d characters at most", documents.MaxReminderNote)
	case errors.Is(err, documents.ErrTooManyReminders):
		return Denied("the user already has %d reminders waiting, the most allowed", documents.MaxChatReminders)
	default:
		return documentError(err)
	}
}
