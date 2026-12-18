package documents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// NotificationTaskComment is the kind of the notification of a task's new
// thread or reply; its data is the project, the task (and its parent for a
// sub-task), the thread, the comment and why the member is notified
// ([CommentReason]).
const NotificationTaskComment = "task.comment"

// Live events of task comments, published to the project's audience (see
// [projects.Instance.PublishLive]).
const (
	EventTaskCommentCreated         = "task.comment.created"
	EventTaskCommentUpdated         = "task.comment.updated"
	EventTaskCommentDeleted         = "task.comment.deleted"
	EventTaskCommentReactionAdded   = "task.comment.reaction.added"
	EventTaskCommentReactionRemoved = "task.comment.reaction.removed"
)

// ErrInvalidThreadActivity is returned when a task thread is opened on an
// activity that is not the actor's own status change, completion,
// reopening, archiving or unarchiving of the task, or that already has a
// thread.
var ErrInvalidThreadActivity = errors.New("invalid thread activity")

// StatusChangeKind is the kind of status change a task thread is opened
// on.
type StatusChangeKind string

const (
	// ChangeStatus is a change of status (an `update` activity detailed
	// `status`).
	ChangeStatus StatusChangeKind = "status"
	// ChangeComplete is a completion.
	ChangeComplete StatusChangeKind = "complete"
	// ChangeClose is a closing: the task done without being completed.
	ChangeClose StatusChangeKind = "close"
	// ChangeReopen is a reopening, of a completed or a closed task.
	ChangeReopen StatusChangeKind = "reopen"
	// ChangeArchive is an archiving.
	ChangeArchive StatusChangeKind = "archive"
	// ChangeUnarchive is an unarchiving.
	ChangeUnarchive StatusChangeKind = "unarchive"
)

// StatusChange is the status change a task thread was opened on, as it
// was then: Status and Name are the task's status right after it (a zero
// Status is the implicit "todo", with no Name), kept when the status is
// later renamed or deleted.
type StatusChange struct {
	// Activity is the change's activity; zero once the retention swept
	// it.
	Activity types.NullIDV7
	Kind     StatusChangeKind
	Status   types.NullIDV7
	Name     *string
}

// CommentReason is why a member gets a task comment's notification.
type CommentReason string

const (
	// ReasonMention is a member the comment mentions; it wins over the
	// others.
	ReasonMention CommentReason = "mention"
	// ReasonAssignee is the task's assignee.
	ReasonAssignee CommentReason = "assignee"
	// ReasonCreator is who created the task.
	ReasonCreator CommentReason = "creator"
	// ReasonParticipant is who opened the thread or wrote in it.
	ReasonParticipant CommentReason = "participant"
)

// CreateTaskThreadParams carries a new task thread and its first comment.
type CreateTaskThreadParams struct {
	Workspace types.IDV7
	Task      projects.Task
	// Activity, when set, is the status change the thread is opened on: the
	// actor's own `update` (status), `complete` or `archive` activity on
	// the task, without a thread yet ([ErrInvalidThreadActivity]).
	Activity *types.IDV7
	Body     []NewBlock
	Actor    types.IDV7
}

// taskCommentData is the data of a task comment notification.
type taskCommentData struct {
	Project    types.IDV7    `json:"project"`
	Task       types.IDV7    `json:"task"`
	ParentTask *types.IDV7   `json:"parent_task,omitempty"`
	Thread     types.IDV7    `json:"thread"`
	Comment    types.IDV7    `json:"comment"`
	Reason     CommentReason `json:"reason"`
}

// taskCommentEvent is the data of the task comment events.
type taskCommentEvent struct {
	Project       types.IDV7  `json:"project"`
	Task          types.IDV7  `json:"task"`
	ParentTask    *types.IDV7 `json:"parent_task,omitempty"`
	Thread        types.IDV7  `json:"thread"`
	Comment       types.IDV7  `json:"comment"`
	CommentsCount *int64      `json:"comments_count,omitempty"`
	User          *types.IDV7 `json:"user,omitempty"`
	Emoji         string      `json:"emoji,omitempty"`
}

// TaskThreads lists the threads of a task, oldest first, with their
// comments. Deleted replies are left out; a deleted first comment stays,
// without a body, while replies to it remain; a thread without a comment
// left is not listed.
func (i *Instance) TaskThreads(ctx context.Context, task types.IDV7) ([]Thread, error) {
	q := i.db.Read().GetRepository()
	rows, err := q.SelectTaskThreads(ctx, task)
	if err != nil {
		i.logger.Warn("failed to list task threads", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 {
		return []Thread{}, nil
	}
	ids := make([]types.IDV7, len(rows))
	for idx, r := range rows {
		ids[idx] = r.DocumentsThread.ID
	}
	comments, err := q.SelectThreadComments(ctx, ids)
	if err != nil {
		i.logger.Warn("failed to list comments", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Thread, 0, len(rows))
	for _, r := range rows {
		t := threadFromDB(&r.DocumentsThread)
		if t.StatusChange != nil {
			t.StatusChange.Activity = r.ChangeActivity
		}
		for _, c := range comments {
			if c.Thread == t.ID {
				t.Comments = append(t.Comments, commentFromDB(c))
			}
		}
		if t.Comments = shownTaskComments(t.Comments); len(t.Comments) > 0 {
			out = append(out, t)
		}
	}
	if err = i.threadsDetails(ctx, q, out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateTaskThread opens a thread on a task, with its first comment,
// optionally on a status change of the actor's ([ErrInvalidThreadActivity]).
// It records a `comment` activity on the task, notifies the members the
// comment concerns and tells the project. With `tx`, it runs in the
// caller's transaction: a status change and the thread on it are saved
// together.
func (i *Instance) CreateTaskThread(ctx context.Context, params CreateTaskThreadParams, tx ...pgx.Tx) (Thread, error) {
	var out Thread
	err := i.write(ctx, tx, func(q repository.TXQuerier, inTx pgx.Tx) error {
		change, err := i.threadStatusChange(ctx, q, inTx, params)
		if err != nil {
			return err
		}
		insert := &repository.InsertTaskThreadParams{
			Workspace: params.Workspace, Task: params.Task.ID, CreatedBy: types.NewNullIDV7FromIDV7(&params.Actor),
		}
		if change != nil {
			insert.ChangeKind = db.FromString(string(change.Kind))
			insert.ChangeStatus, insert.ChangeStatusName = change.Status, db.FromStringPTR(change.Name)
		}
		row, err := q.InsertTaskThread(ctx, insert)
		if err != nil {
			i.logger.Warn("failed to open a task thread", zap.Error(err))
			return db.Error(err)
		}
		out = threadFromDB(row)
		if change != nil {
			if err = i.linkThreadActivity(ctx, q, *params.Activity, row.ID); err != nil {
				return err
			}
			out.StatusChange.Activity = types.NewNullIDV7FromIDV7(params.Activity)
		}
		c, err := i.addComment(ctx, q, inTx, params.Workspace, row.ID, params.Body, &params.Actor, true)
		if err != nil {
			return err
		}
		c.task = &params.Task
		out.Comments = []Comment{c}
		if _, err = i.projects.RecordActivity(ctx, projects.RecordActivityParams{
			User: params.Actor, Project: params.Task.Project, Subject: taskSubject(params.Task),
			SubjectID: params.Task.ID, Action: repository.ProjectActivityActionComment, Thread: &row.ID,
		}, inTx); err != nil {
			return fmt.Errorf("failed to record a comment activity: %w", err)
		}
		if err = i.notifyTaskComment(ctx, q, inTx, params.Workspace, params.Task, c, params.Body); err != nil {
			return err
		}
		if err = i.commentMentioned(ctx, inTx, params.Workspace, c, params.Body, nil); err != nil {
			return err
		}
		return i.publishTaskComment(ctx, q, inTx, params.Task, c, EventTaskCommentCreated)
	})
	return out, err
}

// ReplyTask adds a comment to a thread of a task, notifies the members it
// concerns and tells the project.
func (i *Instance) ReplyTask(
	ctx context.Context,
	workspace types.IDV7,
	task projects.Task,
	thread types.IDV7,
	body []NewBlock,
	actor types.IDV7,
) (Comment, error) {
	var out Comment
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if err := i.requireTaskThread(ctx, q, task.ID, thread); err != nil {
			return err
		}
		c, err := i.addComment(ctx, q, tx, workspace, thread, body, &actor, true)
		if err != nil {
			return err
		}
		c.task = &task
		out = c
		if err = i.notifyTaskComment(ctx, q, tx, workspace, task, c, body); err != nil {
			return err
		}
		if err = i.commentMentioned(ctx, tx, workspace, c, body, nil); err != nil {
			return err
		}
		return i.publishTaskComment(ctx, q, tx, task, c, EventTaskCommentCreated)
	})
	return out, err
}

// TaskComment returns a comment of a task, not deleted.
func (i *Instance) TaskComment(ctx context.Context, task projects.Task, id types.IDV7) (Comment, error) {
	q := i.db.Read().GetRepository()
	c, err := q.SelectComment(ctx, id)
	if db.IsErrNotFound(err) {
		return Comment{}, ErrNoSuchComment
	}
	if err != nil {
		i.logger.Warn("failed to read a comment", zap.Error(err))
		return Comment{}, db.Error(err)
	}
	if err = i.requireTaskThread(ctx, q, task.ID, c.Thread); err != nil || c.DeletedAt.Valid {
		return Comment{}, ErrNoSuchComment
	}
	out := commentFromDB(c)
	out.task = &task
	if err = i.commentsDetails(ctx, q, []*Comment{&out}); err != nil {
		return Comment{}, err
	}
	return out, nil
}

// DescribeTaskComment reads a task comment notification in an email.
func (i *Instance) DescribeTaskComment(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data taskCommentData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	t, err := i.projects.GetTask(ctx, data.Task, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	line := notifications.EmailLine{Kind: mailing.ItemComment, Subject: t.Name, Place: l.Get("Projects")}
	switch {
	case data.Reason == ReasonMention && actor != "":
		line.Text = l.Get("%s mentioned you in a comment on #%d %s", actor, t.Number, t.Name)
	case actor != "":
		line.Text = l.Get("%s commented on #%d %s", actor, t.Number, t.Name)
	default:
		line.Text = l.Get("New comment on #%d %s", t.Number, t.Name)
	}
	return line, true
}

// threadStatusChange checks the activity a task thread is opened on, and
// returns its change; nil without one.
func (i *Instance) threadStatusChange(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	params CreateTaskThreadParams,
) (*StatusChange, error) {
	if params.Activity == nil {
		return nil, nil
	}
	a, err := q.SelectActivityForThread(ctx, *params.Activity)
	if db.IsErrNotFound(err) {
		return nil, ErrInvalidThreadActivity
	}
	if err != nil {
		i.logger.Warn("failed to read the activity of a thread", zap.Error(err))
		return nil, db.Error(err)
	}
	kind, ok := activityChange(a)
	if !ok || !a.User.Valid || a.User.IDV7 != params.Actor || a.SubjectID != params.Task.ID || a.Thread.Valid ||
		(a.Subject != repository.ProjectActivitySubjectTask && a.Subject != repository.ProjectActivitySubjectSubTask) {
		return nil, ErrInvalidThreadActivity
	}
	change := &StatusChange{Kind: kind, Status: params.Task.Status}
	if !change.Status.Valid {
		return change, nil
	}
	s, err := i.projects.GetTaskStatus(ctx, change.Status.IDV7, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to read the status of a thread: %w", err)
	}
	change.Name = &s.Name
	return change, nil
}

// linkThreadActivity links the activity a thread is opened on to it, once.
func (i *Instance) linkThreadActivity(ctx context.Context, q repository.TXQuerier, activity, thread types.IDV7) error {
	n, err := q.SetActivityThread(ctx, &repository.SetActivityThreadParams{ID: activity, Thread: thread})
	if err != nil {
		i.logger.Warn("failed to link an activity to its thread", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return ErrInvalidThreadActivity
	}
	return nil
}

// requireTaskThread checks a thread is one of a task ([ErrNoSuchThread]).
func (i *Instance) requireTaskThread(ctx context.Context, q repository.Querier, task, thread types.IDV7) error {
	row, err := q.SelectThread(ctx, thread)
	if db.IsErrNotFound(err) {
		return ErrNoSuchThread
	}
	if err != nil {
		i.logger.Warn("failed to read a thread", zap.Error(err))
		return db.Error(err)
	}
	if !row.Task.Valid || row.Task.IDV7 != task {
		return ErrNoSuchThread
	}
	return nil
}

// dropEmptyThread deletes a task thread whose comments are all deleted,
// with them and their bodies.
func (i *Instance) dropEmptyThread(ctx context.Context, q repository.TXQuerier, thread types.IDV7) error {
	live, err := q.CountThreadLiveComments(ctx, thread)
	if err != nil {
		i.logger.Warn("failed to count the comments of a thread", zap.Error(err))
		return db.Error(err)
	}
	if live > 0 {
		return nil
	}
	// Its comments go with it, and their bodies with them (the
	// documents_comments_body_delete trigger).
	if err = q.DeleteThread(ctx, thread); err != nil {
		i.logger.Warn("failed to delete a thread", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// notifyTaskComment notifies the members a task comment concerns, but its
// author: those it mentions, the task's assignee and creator, and those who
// opened the thread or wrote in it; each once, for the first of these
// reasons. Only the members of the project and the workspace admins are.
func (i *Instance) notifyTaskComment(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	workspace types.IDV7,
	task projects.Task,
	c Comment,
	body []NewBlock,
) error {
	reasons, err := i.taskCommentReasons(ctx, q, workspace, task, c, body)
	if err != nil || len(reasons) == 0 {
		return err
	}
	users := make([]types.IDV7, 0, len(reasons))
	for u := range reasons {
		users = append(users, u)
	}
	audience, err := q.SelectTaskCommentAudienceAmong(ctx, &repository.SelectTaskCommentAudienceAmongParams{
		Project: task.Project, Users: users,
	})
	if err != nil {
		i.logger.Warn("failed to read who a task comment may notify", zap.Error(err))
		return db.Error(err)
	}
	for _, reason := range []CommentReason{ReasonMention, ReasonAssignee, ReasonCreator, ReasonParticipant} {
		notified := slices.DeleteFunc(slices.Clone(audience), func(u types.IDV7) bool { return reasons[u] != reason })
		if len(notified) == 0 {
			continue
		}
		data := taskCommentData{
			Project: task.Project, Task: task.ID, ParentTask: parentOf(task), Thread: c.Thread, Comment: c.ID,
			Reason: reason,
		}
		payload, errData := json.Marshal(data)
		if errData != nil {
			return fmt.Errorf("failed to encode a task comment: %w", errData)
		}
		if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
			Workspace: workspace, Users: notified, Kind: NotificationTaskComment, Data: payload,
			Key: NotificationTaskComment + ":" + c.ID.String(), Actor: authorOf(c),
		}); err != nil {
			return fmt.Errorf("failed to notify a task comment: %w", err)
		}
	}
	return nil
}

// taskCommentReasons maps the members a task comment concerns, but its
// author, to why: a mention wins, then the assignee, the creator and the
// participants of the thread.
func (i *Instance) taskCommentReasons(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	task projects.Task,
	c Comment,
	body []NewBlock,
) (map[types.IDV7]CommentReason, error) {
	rank := map[CommentReason]int{ReasonMention: 4, ReasonAssignee: 3, ReasonCreator: 2, ReasonParticipant: 1}
	out := map[types.IDV7]CommentReason{}
	add := func(u types.IDV7, reason CommentReason) {
		if rank[reason] > rank[out[u]] {
			out[u] = reason
		}
	}
	rows, err := q.SelectTaskCommentNotified(ctx, &repository.SelectTaskCommentNotifiedParams{
		Task: task.ID, Thread: c.Thread,
	})
	if err != nil {
		i.logger.Warn("failed to read who a task comment concerns", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, r := range rows {
		add(r.User, CommentReason(r.Reason))
	}
	var m mentioned
	for _, b := range body {
		m.collect(b.Content)
	}
	if len(m.members) > 0 || len(m.groups) > 0 {
		var groupMax *int64
		if len(m.groups) > 0 {
			value, errMax := i.workspaceSettings.Int(ctx, workspace, WorkspaceGroupMentionMax)
			if errMax != nil {
				return nil, fmt.Errorf("failed to read the group mention size: %w", errMax)
			}
			groupMax = &value
		}
		users, errMentioned := i.mentionedMembers(ctx, q, workspace, m, groupMax)
		if errMentioned != nil {
			return nil, errMentioned
		}
		for _, u := range users {
			add(u, ReasonMention)
		}
	}
	if c.Author.Valid {
		delete(out, c.Author.IDV7)
	}
	return out, nil
}

// publishTaskComment tells a task's project one of its comments changed,
// with the task's comment count.
func (i *Instance) publishTaskComment(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	task projects.Task,
	c Comment,
	eventType string,
) error {
	count, err := q.CountTaskComments(ctx, task.ID)
	if err != nil {
		i.logger.Warn("failed to count the comments of a task", zap.Error(err))
		return db.Error(err)
	}
	data := taskCommentEventFor(task, c)
	data.CommentsCount = &count
	return i.projects.PublishLive(ctx, tx, task.Project, eventType, data)
}

// shownTaskComments are the comments of a task thread shown: deleted
// replies left out, and a deleted first comment only while replies to it
// remain. None when no comment is left.
func shownTaskComments(comments []Comment) []Comment {
	out := make([]Comment, 0, len(comments))
	for idx, c := range comments {
		if c.DeletedAt == nil || idx == 0 {
			out = append(out, c)
		}
	}
	if len(out) == 1 && out[0].DeletedAt != nil {
		return nil
	}
	return out
}

// activityChange is the status change kind of an activity a thread can be
// opened on.
func activityChange(a *repository.ProjectsActivity) (StatusChangeKind, bool) {
	detail := db.ToStringPTR(a.Details)
	is := func(want string) bool { return detail != nil && *detail == want }
	switch a.Action {
	case repository.ProjectActivityActionUpdate:
		return ChangeStatus, is("status")
	case repository.ProjectActivityActionComplete:
		if is(projects.ActivityDetailReopened) {
			return ChangeReopen, true
		}
		return ChangeComplete, detail == nil
	case repository.ProjectActivityActionClose:
		if is(projects.ActivityDetailReopened) {
			return ChangeReopen, true
		}
		return ChangeClose, detail == nil
	case repository.ProjectActivityActionArchive:
		if is(projects.ActivityDetailUnarchived) {
			return ChangeUnarchive, true
		}
		return ChangeArchive, detail == nil
	case repository.ProjectActivityActionCreate, repository.ProjectActivityActionComment,
		repository.ProjectActivityActionDelete:
	}
	return "", false
}

// statusChangeFromDB reads the status change of a task thread; nil
// without one. Its activity is read apart.
func statusChangeFromDB(r *repository.DocumentsThread) *StatusChange {
	if !r.ChangeKind.Valid {
		return nil
	}
	return &StatusChange{
		Kind: StatusChangeKind(r.ChangeKind.String), Status: r.ChangeStatus, Name: db.ToStringPTR(r.ChangeStatusName),
	}
}

// taskCommentEventFor is the event data of a comment of a task.
func taskCommentEventFor(task projects.Task, c Comment) taskCommentEvent {
	return taskCommentEvent{
		Project: task.Project, Task: task.ID, ParentTask: parentOf(task), Thread: c.Thread, Comment: c.ID,
	}
}

// authorOf is the author of a comment; nil once their account is deleted.
func authorOf(c Comment) *types.IDV7 {
	if !c.Author.Valid {
		return nil
	}
	return new(c.Author.IDV7)
}

// parentOf is the parent of a sub-task; nil for a top-level task.
func parentOf(t projects.Task) *types.IDV7 {
	if !t.ParentTask.Valid {
		return nil
	}
	return new(t.ParentTask.IDV7)
}

// taskSubject is the activity subject of a task: `sub_task` for a
// sub-task.
func taskSubject(t projects.Task) repository.ProjectActivitySubject {
	if t.IsSubTask() {
		return repository.ProjectActivitySubjectSubTask
	}
	return repository.ProjectActivitySubjectTask
}
