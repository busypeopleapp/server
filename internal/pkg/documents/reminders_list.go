package documents

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ReminderSource is what a reminder came from.
type ReminderSource = repository.DocumentReminderSource

const (
	// ReminderMention is a date mention asking to be reminded ("remind").
	ReminderMention = repository.DocumentReminderSourceMention
	// ReminderTodo is the first date of a to-do not checked.
	ReminderTodo = repository.DocumentReminderSourceTodo
	// ReminderChat is a reminder set from a chat (/remindme).
	ReminderChat = repository.DocumentReminderSourceChat
	// ReminderNote is a reminder set alone: neither of a page nor of a
	// chat, it is its note.
	ReminderNote = repository.DocumentReminderSourceNote
)

// Limits of the reminders members set, from chats or alone.
const (
	// MaxChatReminders is how many reminders set from chats or alone a
	// member has, not sent yet, in a workspace.
	MaxChatReminders = 100
	// MaxRemindersForOthers is how many reminders a member sets for
	// others, not sent yet, in a workspace.
	MaxRemindersForOthers = 50
)

// ReminderState picks reminders by state; empty picks them all.
type ReminderState string

const (
	// ReminderUpcoming is a reminder not due yet, neither done nor turned
	// off: soonest first.
	ReminderUpcoming ReminderState = "upcoming"
	// ReminderSent is a reminder sent.
	ReminderSent ReminderState = "sent"
	// ReminderDisabled is a reminder turned off before it was sent.
	ReminderDisabled ReminderState = "disabled"
	// ReminderOverdue is a reminder due, sent or not, neither done nor
	// turned off: oldest due first.
	ReminderOverdue ReminderState = "overdue"
	// ReminderStateDone is a reminder done: latest done first.
	ReminderStateDone ReminderState = "done"
)

// ErrNoSuchReminder is returned for a reminder that is not the member's,
// or of another workspace.
var ErrNoSuchReminder = errors.New("no such reminder")

// ErrReminderSent is returned when turning off or on a reminder already
// sent.
var ErrReminderSent = errors.New("the reminder is already sent")

// ErrInvalidReminder is returned for a chat reminder with an invalid time
// ("HH:MM") or time zone.
var ErrInvalidReminder = errors.New("invalid reminder")

// ErrNoteTooLong is returned for a note of more than [MaxReminderNote]
// characters set with a description, or of more than
// [MaxUnsplitReminderNote] without one.
var ErrNoteTooLong = errors.New("the note of the reminder is too long")

// ErrDescriptionTooLong is returned for a description of more than
// [MaxReminderDescription] characters.
var ErrDescriptionTooLong = errors.New("the description of the reminder is too long")

// ErrReminderNotEditable is returned when changing the text or the date of
// a reminder of a page, which follows it, or one another member set.
var ErrReminderNotEditable = errors.New("the reminder was not set by its member")

// ErrPrivateNote is returned for a note or a description on a reminder of a private chat:
// it would be stored readable, out of the chat's end-to-end encryption.
var ErrPrivateNote = errors.New("reminders of private chats take no note")

// ErrTooManyReminders is returned when a member has [MaxChatReminders]
// reminders from chats waiting, or set [MaxRemindersForOthers] for others.
var ErrTooManyReminders = errors.New("too many reminders")

// ErrTodoReminder is returned when marking a to-do's reminder done or not:
// it is done as its to-do is, checked in its page or its task completed.
var ErrTodoReminder = errors.New("a to-do's reminder is done as its to-do is")

// ErrNoSuchRecipient is returned when reminding someone who is not an
// active member of the workspace, or does not read the chat it is set
// from.
var ErrNoSuchRecipient = errors.New("no such member reading the chat")

// ErrNoteRequired is returned for a reminder set alone, without a chat,
// and without a note: it would remind of nothing. So is one with a
// description and no note: the clients made before the descriptions would
// show nothing of it.
var ErrNoteRequired = errors.New("the reminder needs a note")

// Reminder is a member's reminder: of a date of a page, or set from a chat.
type Reminder struct {
	ID types.IDV7
	// User is who it reminds; CreatedBy who set it from a chat, themselves
	// or another member (null for a page's).
	User      types.IDV7
	CreatedBy types.NullIDV7
	// Document and DocumentName are its page; null for a chat reminder.
	Document     types.NullIDV7
	DocumentName string
	// Chat and ChatName are the chat a reminder was set from, Message the
	// message it is about (null when none, or deleted since) and Note its
	// title (never for a private chat); Description, the rest of its text,
	// maybe on several lines.
	Chat        types.NullIDV7
	ChatName    string
	Message     types.NullIDV7
	Note        string
	Description string
	// Block is the busypeople.id of the page's top-level block holding the
	// date; null for reminders recorded before blocks were.
	Block types.NullIDV7
	// Date is the day, Time the time of day ("15:04", empty for none) and
	// Zone the time zone (IANA, empty for none) of the date.
	Date   time.Time
	Time   string
	Zone   string
	Source ReminderSource
	// Done tells it is done, since DoneAt: marked by its member, or, for a
	// to-do's, its to-do checked in its page or its linked task completed.
	Done   bool
	DoneAt *time.Time
	// DueAt is when it is (or was) sent: at its time in its zone (or the
	// member's), or at 9:00 in the member's time zone without a time.
	DueAt      time.Time
	SentAt     *time.Time
	DisabledAt *time.Time
}

// ListRemindersParams carries what [Instance.ListReminders] lists.
type ListRemindersParams struct {
	Workspace types.IDV7
	// Viewer is the member whose reminders are listed, of the pages they
	// see.
	Viewer Viewer
	State  ReminderState
	Limit  int32
	Offset int32
}

// ListReminders lists a member's reminders in a workspace, of pages not
// trashed they see, by date and time, with their total.
func (i *Instance) ListReminders(ctx context.Context, params ListRemindersParams) ([]Reminder, int64, error) {
	filter := &repository.SelectDocumentsParams{Workspace: params.Workspace}
	if err := i.newAccess(params.Workspace, params.Viewer).listFilter(ctx, filter); err != nil {
		return nil, 0, err
	}
	zone, err := i.workspaceZone(ctx, params.Workspace, map[types.IDV7]*time.Location{})
	if err != nil {
		return nil, 0, err
	}
	rows, err := i.db.Read().GetRepository().SelectUserReminders(ctx, &repository.SelectUserRemindersParams{
		Workspace: params.Workspace, Viewer: params.Viewer.User, State: string(params.State),
		WorkspaceZone: zone.String(),
		Limit:         params.Limit, Offset: params.Offset,
		AllVisible: filter.AllVisible, VisibleFolders: filter.VisibleFolders, ViewerGroups: filter.ViewerGroups,
		ViewerProjects: filter.ViewerProjects, ViewerAdminProjects: filter.ViewerAdminProjects,
		ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to list reminders", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]Reminder, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.FullCount
		out = append(out, reminderFromDB(listedReminder(r)))
	}
	return out, total, nil
}

// CountReminders counts a member's reminders in a workspace in a state, as
// ListReminders would list them: a badge of the overdue to-dos.
func (i *Instance) CountReminders(ctx context.Context, params ListRemindersParams) (int64, error) {
	params.Limit, params.Offset = 1, 0
	_, total, err := i.ListReminders(ctx, params)
	return total, err
}

// SetReminderDisabled turns a member's reminder off, or back on, and
// returns it. ErrNoSuchReminder when it is not theirs, or they no longer
// see its page or task or read its chat, ErrReminderSent once sent. Tells the member (`reminders.changed`).
func (i *Instance) SetReminderDisabled(
	ctx context.Context,
	workspace, user, id types.IDV7,
	disabled bool,
) (Reminder, error) {
	var out Reminder
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		current, err := i.userReminder(ctx, q, workspace, user, id)
		if err != nil {
			return err
		}
		if err = i.requireReminderSeen(ctx, q, tx, current); err != nil {
			return err
		}
		if current.SentAt != nil {
			return ErrReminderSent
		}
		if _, err = q.SetReminderDisabled(ctx, &repository.SetReminderDisabledParams{
			ID: id, Workspace: workspace, User: user, Disabled: disabled,
		}); err != nil {
			i.logger.Warn("failed to turn a reminder off or on", zap.Error(err))
			return db.Error(err)
		}
		if out, err = i.userReminder(ctx, q, workspace, user, id); err != nil {
			return err
		}
		return i.liveReminders(ctx, tx, workspace, []types.IDV7{user})
	})
	return out, err
}

// SetReminderDone marks a member's reminder done, or not, and returns it,
// sent or not: done, it is not sent; undone once due, it is settled as
// sent rather than sent late. ErrNoSuchReminder when it is not theirs, or
// they no longer see its page or task or read its chat, ErrTodoReminder for a to-do's. Tells the member (`reminders.changed`).
func (i *Instance) SetReminderDone(ctx context.Context, workspace, user, id types.IDV7, done bool) (Reminder, error) {
	var out Reminder
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		current, err := i.userReminder(ctx, q, workspace, user, id)
		if err != nil {
			return err
		}
		if err = i.requireReminderSeen(ctx, q, tx, current); err != nil {
			return err
		}
		if current.Source == ReminderTodo {
			return ErrTodoReminder
		}
		if _, err = q.SetReminderDone(ctx, &repository.SetReminderDoneParams{
			ID: id, Workspace: workspace, User: user, Done: done, Due: !current.DueAt.After(time.Now()),
		}); err != nil {
			i.logger.Warn("failed to mark a reminder done", zap.Error(err))
			return db.Error(err)
		}
		if out, err = i.userReminder(ctx, q, workspace, user, id); err != nil {
			return err
		}
		return i.liveReminders(ctx, tx, workspace, []types.IDV7{user})
	})
	return out, err
}

// userReminder returns a member's reminder in a workspace;
// ErrNoSuchReminder when it is not theirs.
func (i *Instance) userReminder(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, user, id types.IDV7,
) (Reminder, error) {
	zone, err := i.workspaceZone(ctx, workspace, map[types.IDV7]*time.Location{})
	if err != nil {
		return Reminder{}, err
	}
	row, err := q.SelectUserReminder(ctx, &repository.SelectUserReminderParams{
		ID: id, Workspace: workspace, User: user, WorkspaceZone: zone.String(),
	})
	if db.IsErrNotFound(err) {
		return Reminder{}, ErrNoSuchReminder
	}
	if err != nil {
		i.logger.Warn("failed to read a reminder", zap.Error(err))
		return Reminder{}, db.Error(err)
	}
	return reminderFromDB(row), nil
}

// requireReminderSeen checks a member still sees the document of their
// reminder, or reads its chat, if any: ErrNoSuchReminder otherwise.
func (i *Instance) requireReminderSeen(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	r Reminder,
) error {
	if r.Chat.Valid {
		readable, err := q.SelectReminderChatReadable(ctx, &repository.SelectReminderChatReadableParams{
			Chat: r.Chat.IDV7, Member: r.User,
		})
		if err != nil {
			i.logger.Warn("failed to check the chat of a reminder", zap.Error(err))
			return db.Error(err)
		}
		if !readable {
			return ErrNoSuchReminder
		}
	}
	if !r.Document.Valid {
		return nil
	}
	row, err := q.SelectDocumentByID(ctx, r.Document.IDV7)
	if err != nil {
		i.logger.Warn("failed to read a reminded page", zap.Error(err))
		return db.Error(err)
	}
	seeing, err := i.seeing(ctx, tx, documentFromDB(row), []types.IDV7{r.User}, map[types.IDV7]bool{})
	if err != nil {
		return err
	}
	if len(seeing) == 0 {
		return ErrNoSuchReminder
	}
	return nil
}

// CreateReminderParams carries a reminder a member sets, from a chat or
// alone.
type CreateReminderParams struct {
	Workspace types.IDV7
	// User is who it reminds: CreatedBy (/remindme), or another active
	// member, who reads the chat too when set from one (/remind @paul).
	User      types.IDV7
	CreatedBy types.IDV7
	// Chat is the chat it is set from; null for a reminder set alone,
	// which needs a Note.
	Chat types.NullIDV7
	// Message is the message it is about, if any; the caller checked it is
	// of the chat and that the member reads the chat.
	Message types.NullIDV7
	// Private tells the chat is private: its reminders take no text.
	Private bool
	// Note is its title, of [MaxReminderNote] characters at most with a
	// Description. A nil one is a client that knows none: its longer notes
	// are split, see [SplitReminderNote].
	Note        string
	Description *string
	// Date is the day, Time the time of day ("15:04", empty for 9:00 in
	// the member's time zone) and Zone the time zone (IANA, empty for the
	// member's).
	Date time.Time
	Time string
	Zone string
}

// CreateReminder records a reminder a member sets, for themselves
// (/remindme) or for another active member (/remind @paul): from a chat
// (who reads it), or alone, with a note (source note). ErrInvalidReminder,
// ErrNoteRequired, ErrNoteTooLong, ErrDescriptionTooLong, ErrPrivateNote,
// ErrNoSuchRecipient or ErrTooManyReminders when it cannot be. Tells both.
func (i *Instance) CreateReminder(ctx context.Context, p CreateReminderParams) (Reminder, error) {
	note, description, err := checkChatReminder(p)
	if err != nil {
		return Reminder{}, err
	}
	var out Reminder
	err = i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if p.User != p.CreatedBy {
			if errUser := i.checkRecipient(ctx, q, p); errUser != nil {
				return errUser
			}
		}
		count, errCount := q.CountUpcomingSetReminders(ctx, &repository.CountUpcomingSetRemindersParams{
			Workspace: p.Workspace, User: p.User,
		})
		if errCount != nil {
			i.logger.Warn("failed to count reminders", zap.Error(errCount))
			return db.Error(errCount)
		}
		if count >= MaxChatReminders {
			return ErrTooManyReminders
		}
		source := ReminderChat
		if !p.Chat.Valid {
			source = ReminderNote
		}
		id, errInsert := q.InsertSetReminder(ctx, &repository.InsertSetReminderParams{
			Workspace: p.Workspace, User: p.User, RemindDate: db.FromDate(p.Date), RemindTime: clockTime(p.Time),
			Zone: db.NullString(p.Zone), Chat: p.Chat, Message: p.Message, Source: source,
			Note: db.NullString(note), CreatedBy: types.NewNullIDV7FromIDV7(&p.CreatedBy),
			Description: db.NullString(description),
		})
		if errInsert != nil {
			i.logger.Warn("failed to record a reminder", zap.Error(errInsert))
			return db.Error(errInsert)
		}
		var errRead error
		if out, errRead = i.userReminder(ctx, q, p.Workspace, p.User, id); errRead != nil {
			return errRead
		}
		return i.liveReminders(ctx, tx, p.Workspace, []types.IDV7{p.User, p.CreatedBy})
	})
	return out, err
}

// UpdateReminderParams carries the changes of a reminder: nil keeps a value,
// an empty text clears it.
type UpdateReminderParams struct {
	Workspace types.IDV7
	User      types.IDV7
	ID        types.IDV7
	// Note and Description are its text: a note stays needed alone, and with
	// a description.
	Note        *string
	Description *string
	Date        *time.Time
	// Time is the time of day ("15:04", empty for 9:00) and Zone the time
	// zone (IANA, empty for the member's).
	Time *string
	Zone *string
}

// GetReminder returns a reminder of a member, or one they set for another.
// ErrNoSuchReminder when it is neither, or, for their own, when they no
// longer see its page or read its chat, as [Instance.ListReminders].
func (i *Instance) GetReminder(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
	id types.IDV7,
) (Reminder, error) {
	zone, err := i.workspaceZone(ctx, workspace, map[types.IDV7]*time.Location{})
	if err != nil {
		return Reminder{}, err
	}
	q := i.db.Read().GetRepository()
	row, err := q.SelectReachableReminder(ctx, &repository.SelectReachableReminderParams{
		ID: id, Workspace: workspace, Viewer: viewer.User, WorkspaceZone: zone.String(),
	})
	if db.IsErrNotFound(err) {
		return Reminder{}, ErrNoSuchReminder
	}
	if err != nil {
		i.logger.Warn("failed to read a reminder", zap.Error(err))
		return Reminder{}, db.Error(err)
	}
	found := repository.SelectUserReminderRow(*row)
	r := reminderFromDB(&found)
	if r.User != viewer.User {
		return r, nil
	}
	switch {
	case r.Chat.Valid:
		readable, errChat := q.SelectReminderChatReadable(ctx, &repository.SelectReminderChatReadableParams{
			Chat: r.Chat.IDV7, Member: viewer.User,
		})
		if errChat != nil {
			i.logger.Warn("failed to check the chat of a reminder", zap.Error(errChat))
			return Reminder{}, db.Error(errChat)
		}
		if !readable {
			return Reminder{}, ErrNoSuchReminder
		}
	case r.Document.Valid:
		d, errDoc := i.Get(ctx, r.Document.IDV7)
		if errDoc != nil {
			return Reminder{}, errDoc
		}
		levels, errLevels := i.newAccess(workspace, viewer).documentLevels(ctx, []Document{d})
		if errLevels != nil {
			return Reminder{}, errLevels
		}
		if levels[d.ID] < LevelView {
			return Reminder{}, ErrNoSuchReminder
		}
	}
	return r, nil
}

// UpdateReminder changes the text or the date of a reminder a member set
// for themselves, from a chat or alone, until it is sent, and returns it.
// ErrNoSuchReminder when it is not theirs, or they no longer read its chat,
// ErrReminderNotEditable for a
// page's or one another member set, ErrReminderSent once sent, else the
// errors of [Instance.CreateReminder]. Tells the member
// (`reminders.changed`).
func (i *Instance) UpdateReminder(ctx context.Context, p UpdateReminderParams) (Reminder, error) {
	var out Reminder
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		current, err := i.userReminder(ctx, q, p.Workspace, p.User, p.ID)
		if err != nil {
			return err
		}
		if current.Source != ReminderChat && current.Source != ReminderNote || current.CreatedBy.IDV7 != p.User {
			return ErrReminderNotEditable
		}
		if err = i.requireReminderSeen(ctx, q, tx, current); err != nil {
			return err
		}
		if current.SentAt != nil {
			return ErrReminderSent
		}
		params, err := i.checkReminderChanges(ctx, q, current, p)
		if err != nil {
			return err
		}
		changed, err := q.UpdateSetReminder(ctx, params)
		if err != nil {
			i.logger.Warn("failed to change a reminder", zap.Error(err))
			return db.Error(err)
		}
		if changed == 0 { // sent meanwhile
			return ErrReminderSent
		}
		if out, err = i.userReminder(ctx, q, p.Workspace, p.User, p.ID); err != nil {
			return err
		}
		return i.liveReminders(ctx, tx, p.Workspace, []types.IDV7{p.User})
	})
	return out, err
}

// ListRemindersSetForOthers lists the reminders a member set for others in
// a workspace, by when they are due, with their total.
func (i *Instance) ListRemindersSetForOthers(
	ctx context.Context,
	workspace, creator types.IDV7,
	limit, offset int32,
) ([]Reminder, int64, error) {
	zone, err := i.workspaceZone(ctx, workspace, map[types.IDV7]*time.Location{})
	if err != nil {
		return nil, 0, err
	}
	rows, err := i.db.Read().
		GetRepository().
		SelectRemindersSetForOthers(ctx, &repository.SelectRemindersSetForOthersParams{
			Workspace: workspace, Creator: creator, WorkspaceZone: zone.String(), Limit: limit, Offset: offset,
		})
	if err != nil {
		i.logger.Warn("failed to list reminders set for others", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]Reminder, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.FullCount
		listed := repository.SelectUserRemindersRow(*r)
		out = append(out, reminderFromDB(listedReminder(&listed)))
	}
	return out, total, nil
}

// CancelReminder cancels a reminder a member set for another, before it is
// sent; ErrNoSuchReminder otherwise. Tells both.
func (i *Instance) CancelReminder(ctx context.Context, workspace, creator, id types.IDV7) error {
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		users, err := q.DeleteReminderSetForOther(ctx, &repository.DeleteReminderSetForOtherParams{
			ID: id, Workspace: workspace, Creator: creator,
		})
		if err != nil {
			i.logger.Warn("failed to cancel a reminder", zap.Error(err))
			return db.Error(err)
		}
		if len(users) == 0 {
			return ErrNoSuchReminder
		}
		return i.liveReminders(ctx, tx, workspace, append(users, creator))
	})
}

// checkReminderChanges checks the changes of a reminder, and gives what to
// write.
func (i *Instance) checkReminderChanges(
	ctx context.Context,
	q repository.TXQuerier,
	current Reminder,
	p UpdateReminderParams,
) (*repository.UpdateSetReminderParams, error) {
	out := &repository.UpdateSetReminderParams{ID: p.ID, Workspace: p.Workspace, User: p.User}
	// What it becomes, checked as a new one.
	next := CreateReminderParams{
		Chat:        current.Chat,
		Note:        current.Note,
		Description: &current.Description,
		Time:        current.Time,
		Zone:        current.Zone,
	}
	if p.Note != nil {
		next.Note = cleanReminderNote(*p.Note)
		out.Note = db.FromStringPTR(&next.Note)
	}
	if p.Description != nil {
		next.Description = new(cleanReminderDescription(*p.Description))
		out.Description = db.FromStringPTR(next.Description)
	}
	if p.Date != nil {
		out.RemindDate = db.FromDate(*p.Date)
	}
	if p.Time != nil {
		next.Time = *p.Time
		out.SetTime, out.RemindTime = true, clockTime(*p.Time)
	}
	if p.Zone != nil {
		next.Zone = *p.Zone
		out.Zone = db.FromStringPTR(p.Zone)
	}
	text := p.Note != nil || p.Description != nil
	if text && current.Chat.Valid {
		var err error
		if next.Private, err = q.SelectReminderChatPrivate(ctx, current.Chat.IDV7); err != nil {
			i.logger.Warn("failed to read the chat of a reminder", zap.Error(err))
			return nil, db.Error(err)
		}
	}
	if !text {
		// A note longer than the limit, from a server of the version before,
		// does not keep its date from changing.
		next.Description = nil
	}
	if _, _, err := checkChatReminder(next); err != nil {
		return nil, err
	}
	return out, nil
}

// checkRecipient checks another member can be reminded: an active member
// of the workspace, who reads the chat it is set from if any, and the
// setter has fewer than [MaxRemindersForOthers] waiting.
func (i *Instance) checkRecipient(ctx context.Context, q repository.TXQuerier, p CreateReminderParams) error {
	active, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
		Workspace: p.Workspace, Users: []types.IDV7{p.User},
	})
	if err != nil {
		i.logger.Warn("failed to check a reminded member", zap.Error(err))
		return db.Error(err)
	}
	if len(active) == 0 {
		return ErrNoSuchRecipient
	}
	if p.Chat.Valid {
		readable, errChat := q.SelectReminderChatReadable(ctx, &repository.SelectReminderChatReadableParams{
			Chat: p.Chat.IDV7, Member: p.User,
		})
		if errChat != nil {
			i.logger.Warn("failed to check a reminded chat", zap.Error(errChat))
			return db.Error(errChat)
		}
		if !readable {
			return ErrNoSuchRecipient
		}
	}
	count, err := q.CountRemindersSetForOthers(ctx, &repository.CountRemindersSetForOthersParams{
		Workspace: p.Workspace, CreatedBy: types.NewNullIDV7FromIDV7(&p.CreatedBy),
	})
	if err != nil {
		i.logger.Warn("failed to count reminders set for others", zap.Error(err))
		return db.Error(err)
	}
	if count >= MaxRemindersForOthers {
		return ErrTooManyReminders
	}
	return nil
}

// reminderFromDB maps a reminder row.
func reminderFromDB(r *repository.SelectUserReminderRow) Reminder {
	return Reminder{
		ID:           r.ID,
		User:         r.User,
		CreatedBy:    r.CreatedBy,
		Document:     r.Document,
		DocumentName: r.DocumentName.String,
		Block:        r.Block,
		Chat:         r.Chat,
		ChatName:     r.ChatName.String,
		Message:      r.Message,
		Note:         r.Note.String,
		Description:  r.Description.String,
		Date:         r.RemindDate.Time,
		Time:         clockOf(r.RemindTime),
		Zone:         r.Zone.String,
		Source:       r.Source,
		Done:         r.Done,
		DoneAt:       db.ToTimePTR(r.DoneAt),
		DueAt:        r.DueAt,
		SentAt:       db.ToTimePTR(r.SentAt),
		DisabledAt:   db.ToTimePTR(r.DisabledAt),
	}
}

// checkChatReminder checks a reminder's time, zone and text, and returns its
// note and description: one set alone, or with a description, needs a note.
func checkChatReminder(p CreateReminderParams) (string, string, error) {
	if p.Time != "" && !clockTime(p.Time).Valid {
		return "", "", fmt.Errorf("%w: time %q is not HH:MM", ErrInvalidReminder, p.Time)
	}
	if p.Zone != "" && loadZone(p.Zone) == nil {
		return "", "", fmt.Errorf("%w: unknown time zone %q", ErrInvalidReminder, p.Zone)
	}
	var note, description string
	if p.Description != nil {
		note, description = cleanReminderNote(p.Note), cleanReminderDescription(*p.Description)
	} else {
		if utf8.RuneCountInString(p.Note) > MaxUnsplitReminderNote {
			return "", "", ErrNoteTooLong
		}
		note, description = SplitReminderNote(p.Note)
	}
	switch {
	case p.Private && (note != "" || description != ""):
		return "", "", ErrPrivateNote
	case note == "" && (!p.Chat.Valid || description != ""):
		return "", "", ErrNoteRequired
	case utf8.RuneCountInString(note) > MaxReminderNote:
		return "", "", ErrNoteTooLong
	case utf8.RuneCountInString(description) > MaxReminderDescription:
		return "", "", ErrDescriptionTooLong
	}
	return note, description, nil
}

// listedReminder is a listed reminder row as a single one.
func listedReminder(r *repository.SelectUserRemindersRow) *repository.SelectUserReminderRow {
	return &repository.SelectUserReminderRow{
		ID: r.ID, Workspace: r.Workspace, Document: r.Document, User: r.User, MentionKey: r.MentionKey,
		RemindDate: r.RemindDate, RemindTime: r.RemindTime, Zone: r.Zone, CreatedAt: r.CreatedAt,
		SentAt: r.SentAt, Block: r.Block, Source: r.Source, DisabledAt: r.DisabledAt, Chat: r.Chat,
		Message: r.Message, Note: r.Note, Done: r.Done, DoneAt: r.DoneAt, Task: r.Task, CreatedBy: r.CreatedBy,
		Description: r.Description, DocumentName: r.DocumentName, ChatName: r.ChatName, UserZone: r.UserZone,
		DueAt: r.DueAt,
	}
}
