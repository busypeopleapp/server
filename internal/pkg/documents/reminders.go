package documents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

// NotificationReminder is the kind of the reminder of a date mentioned in
// a page; its data is the reminder, the page and the date (and time).
const NotificationReminder = "document.reminder"

// NotificationChatReminder is the kind of a reminder set from a chat
// (/remindme); its data is the reminder, the chat, maybe a message, the note
// and the start of the description (never for a private chat) and the date
// (and time).
const NotificationChatReminder = "chat.reminder"

// NotificationNoteReminder is the kind of a reminder set alone, neither of
// a page nor of a chat; its data is the reminder, the note, the start of the
// description and who set it.
const NotificationNoteReminder = "reminder"

const (
	// remindersJob names the lock of the reminders job.
	remindersJob = "documents.reminders"
	// remindersPeriod is how often the job sends the reminders due: a
	// reminder set for a time is sent within a minute of it.
	remindersPeriod = time.Minute
	// remindersBatch is how many reminders a run reads at most.
	remindersBatch = 500
	// defaultReminderHour is when a date without a time is reminded, in
	// the member's time zone.
	defaultReminderHour = 9
	// handlerReminderTasks names the broker handler following the
	// completion of the tasks of to-dos.
	handlerReminderTasks = "documents_reminder_tasks"
)

// reminder is a date mention to remind: one asking for it (`remind`), or
// the first date of a to-do, reminded to its task's assignee when linked to
// an assigned task. A checked to-do's is kept done, not created.
type reminder struct {
	key    string
	date   time.Time
	clock  string
	zone   string
	task   *types.IDV7
	block  types.NullIDV7
	source ReminderSource
	// done tells a to-do's is checked (a linked to-do follows its task).
	done bool
}

// chatReminderData is the data of a chat reminder notification.
type chatReminderData struct {
	Reminder types.IDV7     `json:"reminder"`
	Chat     types.IDV7     `json:"chat"`
	Message  types.NullIDV7 `json:"message,omitzero"`
	Note     string         `json:"note,omitempty"`
	// Excerpt is the start of the description.
	Excerpt string `json:"excerpt,omitempty"`
	Date    string `json:"date"`
	Time    string `json:"time,omitempty"`
	// CreatedBy is who set it, when another member (/remind @paul).
	CreatedBy types.NullIDV7 `json:"created_by,omitzero"`
}

// noteReminderData is the data of the notification of a reminder set
// alone: its note, the start of its description, and who set it (the
// member, or another member).
type noteReminderData struct {
	Reminder  types.IDV7 `json:"reminder"`
	Note      string     `json:"note"`
	Excerpt   string     `json:"excerpt,omitempty"`
	CreatedBy types.IDV7 `json:"created_by"`
}

// reminderData is the data of a reminder notification.
type reminderData struct {
	Reminder types.IDV7 `json:"reminder"`
	Document types.IDV7 `json:"document"`
	// Block is the top-level block holding the date; null for a reminder
	// recorded before blocks were.
	Block types.NullIDV7 `json:"block,omitzero"`
	Date  string         `json:"date"`
	Time  string         `json:"time,omitempty"`
}

// afterVersion records a version as a co-editing snapshot, or starts
// co-editing again from it, records its block lineage, moves the threads of the blocks it replaced, notifies the mentions it
// adds and syncs its reminders.
func (i *Instance) afterVersion(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	v mentionVersion,
) error {
	if v.stepsVersion != nil {
		if err := i.snapshotCollab(ctx, q, doc.ID, v.number-1, v.number, *v.stepsVersion); err != nil {
			return err
		}
	} else if err := i.resetCollab(ctx, q, doc.ID, v.number); err != nil {
		return err
	}
	if err := i.recordLineage(ctx, q, v.moves); err != nil {
		return err
	}
	if err := i.moveThreads(ctx, q, tx, doc, v.moves); err != nil {
		return err
	}
	if !v.quiet {
		if err := i.notifyMentions(ctx, q, tx, doc, v); err != nil {
			return err
		}
	}
	return i.syncReminders(ctx, q, tx, doc, v)
}

// syncReminders drops the reminders, not sent, whose date mentions a
// version no longer has, and records those it adds: for the author, or
// the assignee of a to-do's task.
func (i *Instance) syncReminders(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	v mentionVersion,
) error {
	current := collectReminders(slicesContent(v.blocks))
	// Reminders come from versions: none exists without previous dates.
	if len(current) == 0 && len(collectReminders(slicesContentOf(v.previous))) == 0 {
		return nil
	}
	existing, err := q.SelectReminderKeys(ctx, types.NewNullIDV7FromIDV7(&doc.ID))
	if err != nil {
		i.logger.Warn("failed to list the reminders of a page", zap.Error(err))
		return db.Error(err)
	}
	var changed []types.IDV7
	if len(existing) > 0 {
		if changed, err = i.updateReminders(ctx, q, doc, current); err != nil {
			return err
		}
	}
	// A date gets a reminder once, for whoever first set it (or the task's
	// assignee), while not done.
	for _, r := range current {
		if r.done || slices.Contains(existing, r.key) {
			continue
		}
		user, errUser := i.reminded(ctx, tx, r, v.actor)
		if errUser != nil {
			return errUser
		}
		if user == nil {
			continue
		}
		if err = q.InsertReminder(ctx, &repository.InsertReminderParams{
			Workspace:  doc.Workspace,
			Document:   types.NewNullIDV7FromIDV7(&doc.ID),
			User:       *user,
			MentionKey: r.key,
			RemindDate: db.FromDate(r.date),
			RemindTime: clockTime(r.clock),
			Zone:       db.NullString(r.zone),
			Block:      r.block,
			Source:     r.source,
			Task:       types.NewNullIDV7FromIDV7(r.task),
		}); err != nil {
			i.logger.Warn("failed to record a reminder", zap.Error(err))
			return db.Error(err)
		}
		changed = append(changed, *user)
	}
	return i.liveReminders(ctx, tx, doc.Workspace, changed)
}

// updateReminders drops a page's reminders whose dates are gone, points
// the others to the blocks now holding them, and sets whether their to-dos
// are done (one undone once due is settled as sent). Returns whose
// reminders dropped or changed state.
func (i *Instance) updateReminders(
	ctx context.Context,
	q repository.TXQuerier,
	doc *repository.Document,
	current []reminder,
) ([]types.IDV7, error) {
	document := doc.ID
	keys := make([]string, 0, len(current))
	var todoKeys []string
	var dones []bool
	for _, r := range current {
		keys = append(keys, r.key)
		if r.source == ReminderTodo {
			todoKeys, dones = append(todoKeys, r.key), append(dones, r.done)
		}
	}
	changed, err := q.DeleteStaleReminders(ctx, &repository.DeleteStaleRemindersParams{
		Document: types.NewNullIDV7FromIDV7(&document), Keys: keys,
	})
	if err != nil {
		i.logger.Warn("failed to drop stale reminders", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = i.moveReminders(ctx, q, document, current); err != nil {
		return nil, err
	}
	if len(todoKeys) == 0 {
		return changed, nil
	}
	zone, err := i.workspaceZone(ctx, doc.Workspace, map[types.IDV7]*time.Location{})
	if err != nil {
		return nil, err
	}
	done, err := q.UpdateReminderDone(ctx, &repository.UpdateReminderDoneParams{
		Document: types.NewNullIDV7FromIDV7(&document), Keys: todoKeys, Dones: dones, WorkspaceZone: zone.String(),
	})
	if err != nil {
		i.logger.Warn("failed to update the to-dos of reminders", zap.Error(err))
		return nil, db.Error(err)
	}
	return append(changed, done...), nil
}

// moveReminders points the reminders of a page to the blocks now holding
// their dates.
func (i *Instance) moveReminders(
	ctx context.Context,
	q repository.TXQuerier,
	document types.IDV7,
	current []reminder,
) error {
	var params repository.UpdateReminderBlocksParams
	for _, r := range current {
		if r.block.Valid {
			params.Keys = append(params.Keys, r.key)
			params.Blocks = append(params.Blocks, r.block.IDV7)
		}
	}
	if len(params.Keys) == 0 {
		return nil
	}
	params.Document = types.NewNullIDV7FromIDV7(&document)
	if err := q.UpdateReminderBlocks(ctx, &params); err != nil {
		i.logger.Warn("failed to move reminders", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// reminded is who a reminder is for: a to-do's task's assignee, else the
// author; nil without one.
func (i *Instance) reminded(ctx context.Context, tx pgx.Tx, r reminder, actor *types.IDV7) (*types.IDV7, error) {
	if r.task != nil {
		t, err := i.projects.GetTask(ctx, *r.task, tx)
		if err != nil && !errors.Is(err, projects.ErrNoSuchTask) {
			return nil, fmt.Errorf("failed to get task: %w", err)
		}
		if err == nil && t.Assignee.Valid {
			return &t.Assignee.IDV7, nil
		}
	}
	return actor, nil
}

// SetTaskRemindersDone sets whether the reminders of the to-dos linked to
// a task are done, as it is completed or reopened, and tells their members.
func (i *Instance) SetTaskRemindersDone(ctx context.Context, tx pgx.Tx, task types.IDV7, done bool) error {
	q := i.db.Write().GetRepository().WithTx(tx)
	rows, err := q.SetTaskRemindersDone(
		ctx,
		&repository.SetTaskRemindersDoneParams{Task: types.NewNullIDV7FromIDV7(&task), Done: done},
	)
	if err != nil {
		i.logger.Warn("failed to follow a task's to-do reminders", zap.Error(err))
		return db.Error(err)
	}
	byWorkspace := map[types.IDV7][]types.IDV7{}
	for _, r := range rows {
		byWorkspace[r.Workspace] = append(byWorkspace[r.Workspace], r.User)
	}
	for workspace, users := range byWorkspace {
		if err = i.liveReminders(ctx, tx, workspace, users); err != nil {
			return err
		}
	}
	return nil
}

// SendReminders notifies the reminders due by now, to the members who
// still see their page, once each. Runs on one instance at a time; returns
// how many it sent.
func (i *Instance) SendReminders(ctx context.Context, now time.Time) (int, error) {
	sent := 0
	_, err := db.RunExclusive(ctx, i.db, remindersJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		rows, err := q.SelectDueReminders(ctx, &repository.SelectDueRemindersParams{
			Until: db.FromDate(now.UTC().AddDate(0, 0, 1)), Limit: remindersBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list due reminders", zap.Error(err))
			return db.Error(err)
		}
		zones := map[types.IDV7]*time.Location{}
		for _, r := range rows {
			at, errAt := i.reminderInstant(ctx, reminderWhen{
				workspace: r.Workspace, date: r.RemindDate, clock: r.RemindTime, zone: r.Zone, userZone: r.UserZone,
			}, zones)
			if errAt != nil {
				return errAt
			}
			if at.After(now) {
				continue
			}
			notified, errSend := i.sendReminder(ctx, q, tx, r)
			if errSend != nil {
				return errSend
			}
			if notified {
				sent++
			}
		}
		return nil
	})
	return sent, err
}

// sendReminder notifies a reminder to its member if they see its page, and
// marks it sent.
func (i *Instance) sendReminder(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	r *repository.SelectDueRemindersRow,
) (bool, error) {
	if err := q.MarkReminderSent(ctx, r.ID); err != nil {
		i.logger.Warn("failed to mark a reminder sent", zap.Error(err))
		return false, db.Error(err)
	}
	if err := i.liveReminders(ctx, tx, r.Workspace, []types.IDV7{r.User}); err != nil {
		return false, err
	}
	switch r.Source {
	case ReminderChat:
		return i.sendChatReminder(ctx, q, tx, r)
	case ReminderNote:
		return i.sendNoteReminder(ctx, q, tx, r)
	case ReminderMention, ReminderTodo:
	}
	doc, err := q.SelectDocumentByID(ctx, r.Document.IDV7)
	if err != nil {
		i.logger.Warn("failed to read a reminded page", zap.Error(err))
		return false, db.Error(err)
	}
	users, err := i.seeing(ctx, tx, documentFromDB(doc), []types.IDV7{r.User}, map[types.IDV7]bool{})
	if err != nil || len(users) == 0 {
		return false, err
	}
	data, err := json.Marshal(reminderData{
		Reminder: r.ID,
		Document: r.Document.IDV7,
		Block:    r.Block,
		Date:     r.RemindDate.Time.Format(time.DateOnly),
		Time:     clockOf(r.RemindTime),
	})
	if err != nil {
		return false, fmt.Errorf("failed to encode a reminder: %w", err)
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: r.Workspace,
		Users:     users,
		Kind:      NotificationReminder,
		Data:      data,
		Key:       NotificationReminder + ":" + r.ID.String(),
	}); err != nil {
		return false, fmt.Errorf("failed to notify a reminder: %w", err)
	}
	return true, nil
}

// sendChatReminder notifies a reminder set from a chat to its member if
// they still read the chat.
func (i *Instance) sendChatReminder(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	r *repository.SelectDueRemindersRow,
) (bool, error) {
	readable, err := q.SelectReminderChatReadable(ctx, &repository.SelectReminderChatReadableParams{
		Chat: r.Chat.IDV7, Member: r.User,
	})
	if err != nil {
		i.logger.Warn("failed to check a reminded chat", zap.Error(err))
		return false, db.Error(err)
	}
	if !readable {
		return false, nil
	}
	payload := chatReminderData{
		Reminder: r.ID, Chat: r.Chat.IDV7, Message: r.Message, Note: r.Note.String,
		Excerpt: reminderExcerpt(r.Description.String),
		Date:    r.RemindDate.Time.Format(time.DateOnly), Time: clockOf(r.RemindTime),
	}
	var actor *types.IDV7
	if r.CreatedBy.Valid && r.CreatedBy.IDV7 != r.User {
		payload.CreatedBy, actor = r.CreatedBy, &r.CreatedBy.IDV7
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return false, fmt.Errorf("failed to encode a reminder: %w", err)
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: r.Workspace,
		Users:     []types.IDV7{r.User},
		Kind:      NotificationChatReminder,
		Data:      data,
		Key:       NotificationChatReminder + ":" + r.ID.String(),
		Actor:     actor,
	}); err != nil {
		return false, fmt.Errorf("failed to notify a reminder: %w", err)
	}
	return true, nil
}

// sendNoteReminder notifies a reminder set alone to its member if they
// are still an active member of the workspace.
func (i *Instance) sendNoteReminder(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	r *repository.SelectDueRemindersRow,
) (bool, error) {
	active, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
		Workspace: r.Workspace, Users: []types.IDV7{r.User},
	})
	if err != nil {
		i.logger.Warn("failed to check a reminded member", zap.Error(err))
		return false, db.Error(err)
	}
	if len(active) == 0 {
		return false, nil
	}
	payload := noteReminderData{
		Reminder: r.ID, Note: r.Note.String, Excerpt: reminderExcerpt(r.Description.String), CreatedBy: r.User,
	}
	var actor *types.IDV7
	if r.CreatedBy.Valid {
		payload.CreatedBy = r.CreatedBy.IDV7
		if r.CreatedBy.IDV7 != r.User {
			actor = &r.CreatedBy.IDV7
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return false, fmt.Errorf("failed to encode a reminder: %w", err)
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: r.Workspace,
		Users:     []types.IDV7{r.User},
		Kind:      NotificationNoteReminder,
		Data:      data,
		Key:       NotificationNoteReminder + ":" + r.ID.String(),
		Actor:     actor,
	}); err != nil {
		return false, fmt.Errorf("failed to notify a reminder: %w", err)
	}
	return true, nil
}

// reminderInstant is when a reminder is due: at its time in its zone (or
// the member's), or at 9:00 in the member's time zone without a time. A
// member without a time zone takes the workspace's, then UTC.
func (i *Instance) reminderInstant(
	ctx context.Context,
	r reminderWhen,
	workspaceZones map[types.IDV7]*time.Location,
) (time.Time, error) {
	zone := loadZone(r.userZone.String)
	if zone == nil {
		var err error
		if zone, err = i.workspaceZone(ctx, r.workspace, workspaceZones); err != nil {
			return time.Time{}, err
		}
	}
	day := r.date.Time
	if !r.clock.Valid {
		return time.Date(day.Year(), day.Month(), day.Day(), defaultReminderHour, 0, 0, 0, zone), nil
	}
	if own := loadZone(r.zone.String); own != nil {
		zone = own
	}
	minutes := int(r.clock.Microseconds / int64(time.Minute/time.Microsecond))
	return time.Date(day.Year(), day.Month(), day.Day(), minutes/60, minutes%60, 0, 0, zone), nil
}

// reminderWhen is what tells when a reminder is due.
type reminderWhen struct {
	workspace types.IDV7
	date      pgtype.Date
	clock     pgtype.Time
	zone      pgtype.Text
	userZone  pgtype.Text
}

// workspaceZone returns the time zone of a workspace (UTC without one),
// once per workspace.
func (i *Instance) workspaceZone(
	ctx context.Context,
	workspace types.IDV7,
	known map[types.IDV7]*time.Location,
) (*time.Location, error) {
	if zone, ok := known[workspace]; ok {
		return zone, nil
	}
	name, err := i.workspaceSettings.String(ctx, workspace, workhours.WorkspaceTimeZone)
	if err != nil {
		return nil, fmt.Errorf("failed to read the workspace time zone: %w", err)
	}
	zone := loadZone(name)
	if zone == nil {
		zone = time.UTC
	}
	known[workspace] = zone
	return zone, nil
}

// DescribeReminder reads a reminder notification in an email.
func (i *Instance) DescribeReminder(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	_ string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data reminderData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	d, err := i.Get(ctx, data.Document, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	when := data.Date
	if data.Time != "" {
		when += " " + data.Time
	}
	name := emailName(d, l)
	return documentLine(l, mailing.ItemReminder, name, l.Get("Reminder: %s in %s", when, name)), true
}

// DescribeChatReminder reads a chat reminder notification in an email:
// its note, or that a chat reminds of something; who set it, when another
// member.
func (i *Instance) DescribeChatReminder(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data chatReminderData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	switch {
	case data.CreatedBy.Valid && actor != "" && data.Note != "":
		return notifications.EmailLine{
			Kind:    mailing.ItemReminder,
			Text:    l.Get("%s reminds you: %s", actor, data.Note),
			Subject: data.Note,
			Place:   l.Get("Chats"),
			Excerpt: emailExcerpt(data.Excerpt),
		}, true
	case data.CreatedBy.Valid && actor != "":
		return notifications.EmailLine{
			Kind:    mailing.ItemReminder,
			Text:    l.Get("%s reminds you of a chat", actor),
			Subject: "",
			Place:   l.Get("Chats"),
		}, true
	case data.Note == "":
		return notifications.EmailLine{
			Kind:    mailing.ItemReminder,
			Text:    l.Get("Reminder from a chat"),
			Subject: "",
			Place:   l.Get("Chats"),
		}, true
	}
	return notifications.EmailLine{
		Kind:    mailing.ItemReminder,
		Text:    l.Get("Reminder: %s", data.Note),
		Subject: data.Note,
		Place:   l.Get("Chats"),
		Excerpt: emailExcerpt(data.Excerpt),
	}, true
}

// DescribeNoteReminder reads the notification of a reminder set alone in
// an email: "Julien reminds you: blah", or "Reminder: blah".
func (i *Instance) DescribeNoteReminder(
	_ context.Context,
	_ pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data noteReminderData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	if n.Actor.Valid && actor != "" {
		return notifications.EmailLine{
			Kind:    mailing.ItemReminder,
			Text:    l.Get("%s reminds you: %s", actor, data.Note),
			Subject: data.Note,
			Place:   "",
			Excerpt: emailExcerpt(data.Excerpt),
		}, true
	}
	return notifications.EmailLine{
		Kind:    mailing.ItemReminder,
		Text:    l.Get("Reminder: %s", data.Note),
		Subject: data.Note,
		Place:   "",
		Excerpt: emailExcerpt(data.Excerpt),
	}, true
}

// registerReminderHandlers follows the completion of tasks, for the
// reminders of their to-dos.
func (i *Instance) registerReminderHandlers() error {
	if err := i.broker.RegisterHandler(handlerReminderTasks, broker.ChannelNormal, messages.TypeTaskCompleted,
		func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
			m, err := messages.FromEnvelope[*messages.TaskCompleted](env)
			if err != nil {
				return err
			}
			return i.SetTaskRemindersDone(ctx, tx, m.TaskID, m.Completed)
		}); err != nil {
		return fmt.Errorf("failed to register the reminder tasks handler: %w", err)
	}
	return nil
}

func (i *Instance) unregisterReminderHandlers() {
	i.broker.UnregisterHandler(handlerReminderTasks, broker.ChannelNormal, messages.TypeTaskCompleted)
}

// runRemindersJob sends the reminders due every [remindersPeriod] until
// the module stops.
func (i *Instance) runRemindersJob() {
	t := time.NewTicker(remindersPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.SendReminders(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("reminders job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("sent reminders", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}

// collectReminders returns the date mentions to remind in contents: those
// asking for it, and the first date of each to-do not checked.
func collectReminders(contents [][]byte) []reminder {
	var out []reminder
	for _, content := range contents {
		if !strings.Contains(string(content), `"`+nodeDateMention+`"`) {
			continue
		}
		node, err := decodeNode(content)
		if err != nil {
			continue
		}
		attrs, _ := node["attrs"].(map[string]any)
		raw, _ := attrs[BlockIDAttr].(string)
		var block types.NullIDV7
		if id, errID := types.NewIDV7(raw); errID == nil {
			block = types.NewNullIDV7FromIDV7(&id)
		}
		walkReminders(node, block, &out)
	}
	return out
}

// walkReminders adds the reminders of a node and what it holds.
func walkReminders(node map[string]any, block types.NullIDV7, out *[]reminder) {
	attrs, _ := node["attrs"].(map[string]any)
	switch typ, _ := node["type"].(string); typ {
	case nodeDateMention:
		if remind, _ := attrs["remind"].(bool); remind {
			addReminder(out, attrs, reminder{block: block, source: ReminderMention})
		}
	case nodeTaskItem:
		addTodoReminder(node, attrs, block, out)
	}
	children, _ := node["content"].([]any)
	for _, raw := range children {
		if child, ok := raw.(map[string]any); ok {
			walkReminders(child, block, out)
		}
	}
}

// addTodoReminder adds the reminder of the first date of a to-do, done
// when it is checked.
func addTodoReminder(node, attrs map[string]any, block types.NullIDV7, out *[]reminder) {
	mention := firstDateMention(node)
	if mention == nil {
		return
	}
	mentionAttrs, _ := mention["attrs"].(map[string]any)
	r := reminder{block: block, source: ReminderTodo}
	r.done, _ = attrs["checked"].(bool)
	raw, _ := attrs["task"].(string)
	if id, err := types.NewIDV7(raw); err == nil {
		r.task = &id
	}
	addReminder(out, mentionAttrs, r)
}

// addReminder adds the reminder of a date mention, once per date, time
// and zone (and task); r carries its block, source and task.
func addReminder(out *[]reminder, attrs map[string]any, r reminder) {
	raw, _ := attrs["date"].(string)
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return
	}
	r.clock, _ = attrs["time"].(string)
	r.zone, _ = attrs["zone"].(string)
	r.date = day
	r.key = raw + "|" + r.clock + "|" + r.zone
	if r.task != nil {
		r.key += "|" + r.task.String()
	}
	if slices.ContainsFunc(*out, func(o reminder) bool { return o.key == r.key }) {
		return
	}
	*out = append(*out, r)
}

// slicesContent returns the contents of new blocks.
func slicesContent(blocks []NewBlock) [][]byte {
	out := make([][]byte, len(blocks))
	for idx, b := range blocks {
		out[idx] = b.Content
	}
	return out
}

// slicesContentOf returns the contents of stored blocks.
func slicesContentOf(blocks []Block) [][]byte {
	out := make([][]byte, len(blocks))
	for idx, b := range blocks {
		out[idx] = b.Content
	}
	return out
}

// loadZone loads a time zone; nil for none or an unknown one.
func loadZone(name string) *time.Location {
	if name == "" {
		return nil
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return zone
}

// clockTime is a time of day ("15:04") as a pgtype value; invalid for none.
func clockTime(clock string) pgtype.Time {
	t, err := time.Parse("15:04", clock)
	if err != nil {
		return pgtype.Time{}
	}
	return pgtype.Time{Microseconds: int64(t.Hour()*60+t.Minute()) * int64(time.Minute/time.Microsecond), Valid: true}
}

// clockOf is a time of day as "15:04"; empty for none.
func clockOf(t pgtype.Time) string {
	if !t.Valid {
		return ""
	}
	minutes := int(t.Microseconds / int64(time.Minute/time.Microsecond))
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}
