package documents

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetReminders lists the caller's reminders in the workspace, by
// date: upcoming, sent and turned off; of the pages they see and the chats
// they read. Chat reminders do not need the documents base.
func (r *Resources) HandleGetReminders(ctx context.Context, in RemindersInput) (route.Response, error) {
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	reminders, total, err := r.documents.ListReminders(ctx, docsModule.ListRemindersParams{
		Workspace: in.WorkspaceID, Viewer: viewer, State: docsModule.ReminderState(in.State),
		Limit: in.Limit(), Offset: in.Offset(),
	})
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out := RemindersOutput{List: make([]ReminderOutput, 0, len(reminders))}
	for _, rem := range reminders {
		out.List = append(out.List, getReminderOutput(rem))
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandleCountReminders counts the caller's reminders in a state, as the
// list would show them: the badge of the overdue to-dos.
func (r *Resources) HandleCountReminders(ctx context.Context, in CountRemindersInput) (route.Response, error) {
	viewer, err := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
	if err != nil {
		return route.Response{}, err
	}
	count, err := r.documents.CountReminders(ctx, docsModule.ListRemindersParams{
		Workspace: in.WorkspaceID, Viewer: viewer, State: docsModule.ReminderState(in.State),
	})
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusOK, Response: RemindersCountOutput{Count: count}}, nil
}

// HandlePostReminder sets a reminder from a chat (/remindme), maybe about
// one of its messages: the caller reads the chat, and a private chat's
// reminder takes no note. Without a chat, the reminder stands alone: its
// note.
func (r *Resources) HandlePostReminder(ctx context.Context, in PostReminderInput) (route.Response, error) {
	loc := locale.Get(ctx)
	day, err := time.Parse(time.DateOnly, in.Date)
	if err != nil {
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("invalid date"))
	}
	params := docsModule.CreateReminderParams{
		Workspace: in.WorkspaceID, User: in.Session.User, CreatedBy: in.Session.User, Note: in.Note,
		Date: day, Time: in.Time, Zone: in.Zone,
	}
	if in.For.Valid {
		params.User = in.For.IDV7
	}
	switch {
	case in.Chat.Valid:
		viewer, errViewer := r.viewer(ctx, in.AuthenticatedWorkspaceUser)
		if errViewer != nil {
			return route.Response{}, errViewer
		}
		c, errChat := r.reminderChat(ctx, in, chats.Actor{User: viewer.User, WorkspaceAdmin: viewer.Admin})
		if errChat != nil {
			return route.Response{}, errChat
		}
		params.Chat, params.Message = in.Chat, in.Message
		params.Private = c.Visibility == repository.ChatVisibilityPrivate
	case in.Message.Valid:
		restErr := resterrors.NewInvalidRequest(loc.Get("a message needs its chat"))
		restErr.FieldError("chat", loc.Get("a message needs its chat"))
		return route.Response{}, restErr
	}
	rem, err := r.documents.CreateReminder(ctx, params)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: getReminderOutput(rem)}, nil
}

// HandleGetRemindersSetForOthers lists the reminders the caller set for
// other members, by when they are due.
func (r *Resources) HandleGetRemindersSetForOthers(
	ctx context.Context,
	in RemindersSetForOthersInput,
) (route.Response, error) {
	reminders, total, err := r.documents.ListRemindersSetForOthers(
		ctx, in.WorkspaceID, in.Session.User, in.Limit(), in.Offset(),
	)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out := RemindersOutput{List: make([]ReminderOutput, 0, len(reminders))}
	for _, rem := range reminders {
		out.List = append(out.List, getReminderOutput(rem))
	}
	resp, restErr := route.MakePaginatedResponse(ctx, out, int64(len(out.List)), in.Offset(), total)
	if restErr != nil {
		return route.Response{}, restErr
	}
	return resp, nil
}

// HandleDeleteReminder cancels a reminder the caller set for another
// member, before it is sent.
func (r *Resources) HandleDeleteReminder(ctx context.Context, in ReminderInput) (http.Header, error) {
	if err := r.documents.CancelReminder(ctx, in.WorkspaceID, in.Session.User, in.ReminderID); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandlePatchReminder marks a reminder of the caller done or not, sent or
// not, and turns it off or back on before it is sent.
func (r *Resources) HandlePatchReminder(ctx context.Context, in PatchReminderInput) (route.Response, error) {
	if in.Done == nil && in.Disabled == nil {
		return route.Response{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("set done or disabled"))
	}
	var rem docsModule.Reminder
	var err error
	if in.Disabled != nil {
		if rem, err = r.documents.SetReminderDisabled(
			ctx, in.WorkspaceID, in.Session.User, in.ReminderID, *in.Disabled,
		); err != nil {
			return route.Response{}, documentError(ctx, err)
		}
	}
	if in.Done != nil {
		if rem, err = r.documents.SetReminderDone(
			ctx,
			in.WorkspaceID,
			in.Session.User,
			in.ReminderID,
			*in.Done,
		); err != nil {
			return route.Response{}, documentError(ctx, err)
		}
	}
	return route.Response{StatusCode: http.StatusOK, Response: getReminderOutput(rem)}, nil
}

// RegisterReminderRoutes registers the reminder routes.
func (r *Resources) RegisterReminderRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/reminders", r.HandleGetReminders,
		route.WithPagination(),
		route.WithResponse(http.StatusOK, &RemindersOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Reminders, by date")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List my reminders")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the caller's reminders in the workspace by when they are due: dates of the pages they see asking to be reminded, first dates of to-dos, and reminders set from the chats they read (/remindme). state picks the upcoming, sent, turned off, or overdue ones (to-dos due, sent or not, neither done nor turned off). Each comes with its page and block, or its chat, message and note; its date, time and zone, when it is due, whether it was sent, and for a to-do whether it is done. A reminders.changed live event tells the caller when one changes.",
		)),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/reminders/count",
		r.HandleCountReminders,
		route.WithResponse(
			http.StatusOK,
			&RemindersCountOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "How many reminders"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Count my reminders")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Counts the caller's reminders in a state as the list shows them, for a badge: state=overdue counts the open to-dos whose date has passed.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/reminders", r.HandlePostReminder,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &ReminderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The reminder")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "A chat the caller does not read, or a message not of it")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Set a reminder")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Sets a reminder for the caller, as /remindme does, or for another active member (for), as /remind @paul does: a day, maybe a time and a time zone. From a chat the caller reads (chat), the member reminded reads it too; it may be about a message of the chat, and have a note (never in a private chat, whose content stays end-to-end encrypted); it is sent as a chat.reminder notification while the member still reads the chat. Without chat, the reminder stands alone: its note is required (422 otherwise, as for a member who is not active), and it is sent as a reminder notification ({note, created_by}) while the member is still active. Sent within a minute of its time, naming who set it. A member has 100 waiting at most, and sets 50 for others at most.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodGet, "/reminders/others", r.HandleGetRemindersSetForOthers,
		route.WithPagination(),
		route.WithResponse(http.StatusOK, &RemindersOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Reminders, by date")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the reminders I set for others")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Lists the reminders the caller set for other members from chats (/remind @paul), by when they are due, sent or not.",
		)),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/reminders/{reminder_id}", r.HandleDeleteReminder,
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a reminder the caller set for another member, or already sent")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Cancel a reminder I set for someone")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Cancels a reminder the caller set for another member, before it is sent. The member can turn it off themselves with PATCH.",
		)),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/reminders/{reminder_id}", r.HandlePatchReminder,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &ReminderOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The reminder")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not a reminder of the caller in the workspace")),
		route.WithResponse(
			http.StatusConflict,
			&resterrors.Error{},
			loc.GetD(
				route.SPECS_DOC_DOMAIN,
				"Turning off a reminder already sent, or marking a to-do's done (check its to-do instead)",
			),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Mark a reminder done, or turn it off")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Marks one of the caller's reminders done or not (done), sent or not: done, it is not sent; undone, it is sent when due, or, already due, overdue without being sent late. A to-do's reminder is done as its to-do is (409): check the to-do or complete its task. disabled turns it off, so it is not sent, or back on, before it is sent. A reminders.changed live event follows. The date stays in the page.",
		)),
	)
}

// reminderChat returns the chat a reminder is set from, which the caller
// reads, checking the message is of it.
func (r *Resources) reminderChat(
	ctx context.Context,
	in PostReminderInput,
	actor chats.Actor,
) (chats.ChatWithMember, error) {
	loc := locale.Get(ctx)
	if in.Message.Valid {
		_, c, err := r.chats.Quote(ctx, in.WorkspaceID, in.Message.IDV7, actor)
		if errors.Is(err, chats.ErrNoSuchMessage) || err == nil && c.ID != in.Chat.IDV7 {
			return chats.ChatWithMember{}, resterrors.NewNotFound(loc.Get("message does not exist in this chat"))
		}
		if err != nil {
			return chats.ChatWithMember{}, chatReaderError(ctx, err)
		}
		return c, nil
	}
	c, err := r.chats.RequireReader(ctx, in.WorkspaceID, in.Chat.IDV7, actor)
	if err != nil {
		return chats.ChatWithMember{}, chatReaderError(ctx, err)
	}
	return c, nil
}

// chatReaderError maps the errors of a chat the caller may not read.
func chatReaderError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, chats.ErrNoSuchChat), errors.Is(err, chats.ErrNotMember), errors.Is(err, chats.ErrBanned):
		return resterrors.NewNotFound(loc.Get("chat does not exist"))
	case errors.Is(err, chats.ErrPrivateUnavailable), errors.Is(err, chats.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("chats are turned off in the workspace"))
	}
	return fmt.Errorf("failed to read the chat: %w", err)
}

// reminderError maps the errors of reminders.
func reminderError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, docsModule.ErrNoSuchReminder):
		return resterrors.NewNotFound(locale.Get(ctx).Get("reminder does not exist"))
	case errors.Is(err, docsModule.ErrReminderSent):
		return resterrors.NewConflict(locale.Get(ctx).Get("the reminder was already sent"))
	case errors.Is(err, docsModule.ErrPrivateNote):
		restErr := resterrors.NewInvalidRequest(locale.Get(ctx).Get("reminders of private chats take no note"))
		restErr.FieldError("note", locale.Get(ctx).Get("reminders of private chats take no note"))
		return restErr
	case errors.Is(err, docsModule.ErrInvalidReminder):
		return resterrors.NewInvalidRequest(
			locale.Get(ctx).Get("invalid reminder: check its time (HH:MM), time zone and note"),
		)
	case errors.Is(err, docsModule.ErrTodoReminder):
		return resterrors.NewConflict(
			locale.Get(ctx).Get("a to-do's reminder is done as its to-do is: check it, or complete its task"),
		)
	case errors.Is(err, docsModule.ErrNoSuchRecipient):
		restErr := resterrors.NewInvalidRequest(locale.Get(ctx).Get("remind an active member who reads this chat"))
		restErr.FieldError("for", locale.Get(ctx).Get("remind an active member who reads this chat"))
		return restErr
	case errors.Is(err, docsModule.ErrNoteRequired):
		restErr := resterrors.NewInvalidRequest(locale.Get(ctx).Get("a reminder without a chat needs a note"))
		restErr.FieldError("note", locale.Get(ctx).Get("a reminder without a chat needs a note"))
		return restErr
	case errors.Is(err, docsModule.ErrTooManyReminders):
		return resterrors.NewPlanQuota(locale.Get(ctx).Get("you have too many reminders waiting"))
	}
	return nil
}

// getReminderOutput maps a reminder.
func getReminderOutput(rem docsModule.Reminder) ReminderOutput {
	out := ReminderOutput{
		ID: rem.ID, User: rem.User, CreatedBy: rem.CreatedBy, Document: rem.Document, Block: rem.Block, Chat: rem.Chat,
		Message: rem.Message,
		Date:    rem.Date.Format(time.DateOnly), Source: string(rem.Source), DueAt: rem.DueAt,
		Sent: rem.SentAt != nil, SentAt: rem.SentAt, Disabled: rem.DisabledAt != nil, DisabledAt: rem.DisabledAt,
		Done: rem.Done, DoneAt: rem.DoneAt,
	}
	if rem.Time != "" {
		out.Time = new(rem.Time)
	}
	if rem.Zone != "" {
		out.Zone = new(rem.Zone)
	}
	if rem.Document.Valid {
		out.DocumentName = new(rem.DocumentName)
	}
	if rem.ChatName != "" {
		out.ChatName = new(rem.ChatName)
	}
	if rem.Note != "" {
		out.Note = new(rem.Note)
	}
	return out
}
