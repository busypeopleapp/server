package documents_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

var activityColumns = []string{
	"id",
	"user",
	"project",
	"subject",
	"subject_id",
	"action",
	"created_at",
	"details",
	"via_app",
	"via_app_name",
	"parent",
	"thread",
	"previous_milestone",
	"previous_milestone_name",
	"previous_sprint",
	"status_from",
	"status_from_name",
	"status_to",
	"status_to_name",
}

func Test_Instance_TaskThreads(t *testing.T) {
	ws, task, status, activity := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	onChange, placeholder, emptied, trimmed := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	opened := time.Now().Add(-time.Hour)
	gone := db.FromTime(time.Now())
	taskID := types.NewNullIDV7FromIDV7(&task)
	thread := func(rows *pgxmock.Rows, id types.IDV7, kind, name pgtype.Text, st, act types.NullIDV7) {
		rows.AddRow(id, ws, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, opened,
			pgtype.Timestamptz{}, types.NullIDV7{}, taskID, kind, st, name, pgtype.Timestamptz{}, act)
	}
	none := types.NullIDV7{}

	i, m := getInstance(t)
	rows := pgxmock.NewRows(append(append([]string{}, threadColumns...), "change_activity"))
	thread(rows, onChange, db.FromString("status"), db.FromString("Doing"), types.NewNullIDV7FromIDV7(&status),
		types.NewNullIDV7FromIDV7(&activity))
	thread(rows, placeholder, pgtype.Text{}, pgtype.Text{}, none, none)
	thread(rows, emptied, pgtype.Text{}, pgtype.Text{}, none, none)
	thread(rows, trimmed, pgtype.Text{}, pgtype.Text{}, none, none)
	m.read.ExpectQuery("-- name: SelectTaskThreads").WithArgs(task).WillReturnRows(rows)

	ids := map[string]types.IDV7{}
	comments := pgxmock.NewRows(commentColumns)
	comment := func(name string, th types.IDV7, deleted pgtype.Timestamptz) {
		ids[name], ids[name+".body"] = types.NewIDV7Random(), types.NewIDV7Random()
		comments.AddRow(ids[name], th, ids[name+".body"], types.NullIDV7{}, opened, pgtype.Timestamptz{}, deleted)
	}
	comment("change", onChange, pgtype.Timestamptz{})
	comment("deleted first", placeholder, gone)
	comment("reply", placeholder, pgtype.Timestamptz{})
	comment("emptied first", emptied, gone)
	comment("emptied reply", emptied, gone)
	comment("first", trimmed, pgtype.Timestamptz{})
	comment("deleted reply", trimmed, gone)
	m.read.ExpectQuery("-- name: SelectThreadComments").
		WithArgs([]types.IDV7{onChange, placeholder, emptied, trimmed}).WillReturnRows(comments)
	m.read.ExpectQuery("-- name: SelectCommentsBodies").
		WithArgs([]types.IDV7{ids["change.body"], ids["reply.body"], ids["first.body"]}).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "created_via_app", "created_via_app_name", "updated_via_app", "updated_via_app_name",
		}))
	m.read.ExpectQuery("-- name: SelectCommentsReactions").
		WithArgs([]types.IDV7{ids["change"], ids["reply"], ids["first"]}).
		WillReturnRows(pgxmock.NewRows([]string{"comment", "emoji", "users"}))

	threads, err := i.TaskThreads(t.Context(), task)
	require.NoError(t, err)
	require.Len(t, threads, 3, "a thread with every comment deleted is gone")

	assert.Equal(t, onChange, threads[0].ID)
	assert.Equal(t, taskID, threads[0].Task)
	assert.False(t, threads[0].Document.Valid)
	assert.Equal(t, &documents.StatusChange{
		Activity: types.NewNullIDV7FromIDV7(&activity), Kind: documents.ChangeStatus,
		Status: types.NewNullIDV7FromIDV7(&status), Name: new("Doing"),
	}, threads[0].StatusChange)

	require.Len(t, threads[1].Comments, 2, "a deleted first comment stays while replies to it remain")
	assert.NotNil(t, threads[1].Comments[0].DeletedAt)
	assert.Equal(t, ids["reply"], threads[1].Comments[1].ID)
	assert.Nil(t, threads[1].StatusChange)

	require.Len(t, threads[2].Comments, 1, "a deleted reply is left out")
	assert.Equal(t, ids["first"], threads[2].Comments[0].ID)
}

func Test_Instance_CreateTaskThread_InvalidActivity(t *testing.T) {
	ws, pid, tid, actor, aid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{ID: tid, Project: pid}
	activity := func(user, subject types.IDV7, action repository.ProjectActivityAction, details pgtype.Text,
		thread types.NullIDV7,
	) *pgxmock.Rows {
		return pgxmock.NewRows(activityColumns).
			AddRow(aid, types.NewNullIDV7FromIDV7(&user), pid, repository.ProjectActivitySubjectTask,
				subject, action, time.Now(), details, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, thread,
				types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{})
	}
	other := types.NewIDV7Random()

	for name, rows := range map[string]*pgxmock.Rows{
		"someone else's":         activity(other, tid, repository.ProjectActivityActionComplete, pgtype.Text{}, types.NullIDV7{}),
		"on another task":        activity(actor, other, repository.ProjectActivityActionComplete, pgtype.Text{}, types.NullIDV7{}),
		"with a thread already":  activity(actor, tid, repository.ProjectActivityActionComplete, pgtype.Text{}, types.NewNullIDV7FromIDV7(&other)),
		"not a status change":    activity(actor, tid, repository.ProjectActivityActionUpdate, db.FromString("due_date"), types.NullIDV7{}),
		"a comment":              activity(actor, tid, repository.ProjectActivityActionComment, pgtype.Text{}, types.NullIDV7{}),
		"a completion, detailed": activity(actor, tid, repository.ProjectActivityActionComplete, db.FromString("x"), types.NullIDV7{}),
		"a closing, detailed":    activity(actor, tid, repository.ProjectActivityActionClose, db.FromString("x"), types.NullIDV7{}),
		"unknown":                nil,
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			q := m.write.ExpectQuery("-- name: SelectActivityForThread").WithArgs(aid)
			if rows == nil {
				q.WillReturnRows(pgxmock.NewRows(activityColumns))
			} else {
				q.WillReturnRows(rows)
			}
			m.write.ExpectRollback()

			_, err := i.CreateTaskThread(t.Context(), documents.CreateTaskThreadParams{
				Workspace: ws, Task: task, Activity: &aid, Actor: actor,
			})
			require.ErrorIs(t, err, documents.ErrInvalidThreadActivity)
		})
	}

	t.Run("one linked to another thread meanwhile", func(t *testing.T) {
		i, m := getInstance(t)
		status, thread := types.NewIDV7Random(), types.NewIDV7Random()
		withStatus := projects.Task{ID: tid, Project: pid, Status: types.NewNullIDV7FromIDV7(&status)}
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectActivityForThread").WithArgs(aid).
			WillReturnRows(activity(actor, tid, repository.ProjectActivityActionUpdate, db.FromString("status"),
				types.NullIDV7{}))
		m.projects.On("GetTaskStatus", mock.Anything, status, mock.Anything).
			Return(projects.TaskStatus{ID: status, Name: "Doing"}, nil).Once()
		m.write.ExpectQuery("-- name: InsertTaskThread").
			WithArgs(ws, tid, types.NewNullIDV7FromIDV7(&actor), db.FromString("status"),
				types.NewNullIDV7FromIDV7(&status), db.FromString("Doing")).
			WillReturnRows(pgxmock.NewRows(threadColumns).AddRow(thread, ws, types.NullIDV7{}, types.NullIDV7{},
				pgtype.Text{}, types.NewNullIDV7FromIDV7(&actor), time.Now(), pgtype.Timestamptz{}, types.NullIDV7{},
				types.NewNullIDV7FromIDV7(&tid), db.FromString("status"), types.NewNullIDV7FromIDV7(&status),
				db.FromString("Doing"), pgtype.Timestamptz{}))
		m.write.ExpectExec("-- name: SetActivityThread").WithArgs(aid, thread).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.write.ExpectRollback()

		_, err := i.CreateTaskThread(t.Context(), documents.CreateTaskThreadParams{
			Workspace: ws, Task: withStatus, Activity: &aid, Actor: actor,
		})
		require.ErrorIs(t, err, documents.ErrInvalidThreadActivity)
	})
}

func Test_Instance_CreateTaskThread_OnClosing(t *testing.T) {
	ws, pid, tid, actor, aid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	for details, kind := range map[string]string{"": "close", projects.ActivityDetailReopened: "reopen"} {
		t.Run(kind, func(t *testing.T) {
			i, m := getInstance(t)
			thread := types.NewIDV7Random()
			detail := pgtype.Text{}
			if details != "" {
				detail = db.FromString(details)
			}
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectActivityForThread").WithArgs(aid).
				WillReturnRows(pgxmock.NewRows(activityColumns).
					AddRow(aid, types.NewNullIDV7FromIDV7(&actor), pid, repository.ProjectActivitySubjectTask,
						tid, repository.ProjectActivityActionClose, time.Now(), detail, types.NullIDV7{},
						pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{},
						pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}))
			m.write.ExpectQuery("-- name: InsertTaskThread").
				WithArgs(ws, tid, types.NewNullIDV7FromIDV7(&actor), db.FromString(kind), types.NullIDV7{},
					pgtype.Text{}).
				WillReturnRows(pgxmock.NewRows(threadColumns).AddRow(thread, ws, types.NullIDV7{},
					types.NullIDV7{}, pgtype.Text{}, types.NewNullIDV7FromIDV7(&actor), time.Now(),
					pgtype.Timestamptz{}, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&tid), db.FromString(kind),
					types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{}))
			// Linked to another thread meanwhile: stops there, the kind checked.
			m.write.ExpectExec("-- name: SetActivityThread").WithArgs(aid, thread).
				WillReturnResult(pgxmock.NewResult("UPDATE", 0))
			m.write.ExpectRollback()

			_, err := i.CreateTaskThread(t.Context(), documents.CreateTaskThreadParams{
				Workspace: ws, Task: projects.Task{ID: tid, Project: pid}, Activity: &aid, Actor: actor,
			})
			require.ErrorIs(t, err, documents.ErrInvalidThreadActivity)
			require.NoError(t, m.write.ExpectationsWereMet())
		})
	}
}

func Test_Instance_TaskComment(t *testing.T) {
	ws, tid, thread, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	task := projects.Task{ID: tid, Project: types.NewIDV7Random()}

	for name, threadTask := range map[string]types.NullIDV7{
		"of another task": types.NewNullIDV7FromIDV7(new(types.NewIDV7Random())),
		"of a page":       {},
	} {
		t.Run("a comment "+name+" is unknown", func(t *testing.T) {
			i, m := getInstance(t)
			expectTaskComment(m, id, thread, pgtype.Timestamptz{})
			m.read.ExpectQuery("-- name: SelectThread").WithArgs(thread).
				WillReturnRows(taskThreadRow(thread, ws, threadTask))

			_, err := i.TaskComment(t.Context(), task, id)
			require.ErrorIs(t, err, documents.ErrNoSuchComment)
		})
	}

	t.Run("a deleted comment is unknown", func(t *testing.T) {
		i, m := getInstance(t)
		expectTaskComment(m, id, thread, db.FromTime(time.Now()))
		m.read.ExpectQuery("-- name: SelectThread").WithArgs(thread).
			WillReturnRows(taskThreadRow(thread, ws, types.NewNullIDV7FromIDV7(&tid)))

		_, err := i.TaskComment(t.Context(), task, id)
		require.ErrorIs(t, err, documents.ErrNoSuchComment)
	})
}

func Test_Instance_CommentReactions(t *testing.T) {
	ws, pid, tid, thread, id, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	parent := types.NewIDV7Random()
	task := projects.Task{ID: tid, Project: pid, ParentTask: types.NewNullIDV7FromIDV7(&parent)}
	// comment reads the comment of the task, as the routes do.
	comment := func(t *testing.T, i *documents.Instance, m mocks) documents.Comment {
		t.Helper()
		body := expectTaskComment(m, id, thread, pgtype.Timestamptz{})
		m.read.ExpectQuery("-- name: SelectThread").WithArgs(thread).
			WillReturnRows(taskThreadRow(thread, ws, types.NewNullIDV7FromIDV7(&tid)))
		m.read.ExpectQuery("-- name: SelectCommentsBodies").WithArgs([]types.IDV7{body}).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "created_via_app", "created_via_app_name", "updated_via_app", "updated_via_app_name",
			}))
		m.read.ExpectQuery("-- name: SelectCommentsReactions").WithArgs([]types.IDV7{id}).
			WillReturnRows(pgxmock.NewRows([]string{"comment", "emoji", "users"}).
				AddRow(id, "🎉", []types.IDV7{actor}))
		c, err := i.TaskComment(t.Context(), task, id)
		require.NoError(t, err)
		require.Equal(t, []documents.Reaction{{Emoji: "🎉", Users: []types.IDV7{actor}}}, c.Reactions)
		return c
	}
	emojis := func(m mocks, n int64, present bool) {
		m.write.ExpectQuery("-- name: SelectCommentEmojis").WithArgs("👍", id).
			WillReturnRows(pgxmock.NewRows([]string{"emojis", "present"}).AddRow(n, present))
	}
	// expectEvent expects the task event of a reaction.
	expectEvent := func(m mocks, event string) {
		m.projects.On("PublishLive", mock.Anything, mock.Anything, pid, event, mock.MatchedBy(func(data any) bool {
			raw, err := json.Marshal(data)
			require.NoError(t, err)
			var got map[string]any
			require.NoError(t, json.Unmarshal(raw, &got))
			return assert.Equal(t, map[string]any{
				"project": pid.String(), "task": tid.String(), "parent_task": parent.String(),
				"thread": thread.String(), "comment": id.String(), "user": actor.String(), "emoji": "👍",
			}, got)
		})).Return(nil).Once()
	}

	t.Run("not one emoji is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		for _, reaction := range []string{"", "ok", "👍👍", "👍 ok", ":+1:"} {
			require.ErrorIs(t, i.AddCommentReaction(t.Context(), ws, c, reaction, actor), documents.ErrInvalidEmoji)
		}
	})

	t.Run("a new emoji past the limit is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		emojis(m, 50, false)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddCommentReaction(t.Context(), ws, c, "👍", actor), documents.ErrTooManyReactions)
	})

	t.Run("an emoji already there is added past the limit, and told", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		emojis(m, 50, true)
		m.write.ExpectExec("-- name: InsertCommentReaction").WithArgs(id, actor, "👍").
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		expectEvent(m, documents.EventTaskCommentReactionAdded)
		m.write.ExpectCommit()
		require.NoError(t, i.AddCommentReaction(t.Context(), ws, c, "👍", actor))
	})

	t.Run("reacting twice tells nothing", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		emojis(m, 1, true)
		m.write.ExpectExec("-- name: InsertCommentReaction").WithArgs(id, actor, "👍").
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		m.write.ExpectCommit()
		require.NoError(t, i.AddCommentReaction(t.Context(), ws, c, "👍", actor))
	})

	t.Run("removing a reaction tells it; removing none tells nothing", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteCommentReaction").WithArgs(id, actor, "👍").
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectEvent(m, documents.EventTaskCommentReactionRemoved)
		m.write.ExpectCommit()
		require.NoError(t, i.RemoveCommentReaction(t.Context(), ws, c, "👍", actor))

		m.write.ExpectBegin()
		m.write.ExpectExec("-- name: DeleteCommentReaction").WithArgs(id, actor, "👍").
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectCommit()
		require.NoError(t, i.RemoveCommentReaction(t.Context(), ws, c, "👍", actor))
	})

	t.Run("a live custom emoji is a reaction; an unknown or deleted one is refused", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ShareLiveWorkspaceEmoji").WithArgs(ws, "party").
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(types.NewIDV7Random()))
		m.write.ExpectQuery("-- name: SelectCommentEmojis").WithArgs(":party:", id).
			WillReturnRows(pgxmock.NewRows([]string{"emojis", "present"}).AddRow(int64(1), false))
		m.write.ExpectExec("-- name: InsertCommentReaction").WithArgs(id, actor, ":party:").
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		m.write.ExpectCommit()
		require.NoError(t, i.AddCommentReaction(t.Context(), ws, c, ":party:", actor))

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ShareLiveWorkspaceEmoji").WithArgs(ws, "gone").WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddCommentReaction(t.Context(), ws, c, ":gone:", actor), documents.ErrInvalidEmoji)
	})

	t.Run("a deleted custom emoji has nothing left to remove", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: ShareLiveWorkspaceEmoji").WithArgs(ws, "gone").WillReturnError(pgx.ErrNoRows)
		m.write.ExpectCommit()
		require.NoError(t, i.RemoveCommentReaction(t.Context(), ws, c, ":gone:", actor))
	})

	t.Run("a database error is one", func(t *testing.T) {
		i, m := getInstance(t)
		c := comment(t, i, m)
		m.write.ExpectBegin()
		emojis(m, 1, false)
		m.write.ExpectExec("-- name: InsertCommentReaction").WithArgs(id, actor, "👍").
			WillReturnError(errors.New("boom"))
		m.write.ExpectRollback()
		require.ErrorIs(t, i.AddCommentReaction(t.Context(), ws, c, "👍", actor), db.ErrDB)
	})
}

func Test_Instance_RemoveEmojiReactions(t *testing.T) {
	ws, page, pid, tid, parent := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random(), types.NewIDV7Random()
	thread, taskComment, me, other := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(),
		types.NewIDV7Random()
	i, m := getInstance(t)
	m.write.ExpectBegin()
	tx, err := m.write.Begin(t.Context())
	require.NoError(t, err)
	none := types.NullIDV7{}
	m.write.ExpectQuery("-- name: DeleteWorkspaceCommentEmojiReactions").WithArgs(":party:", ws).
		WillReturnRows(pgxmock.NewRows([]string{
			"comment", "user_id", "thread", "document", "task", "project", "parent_task",
		}).
			AddRow(types.NewIDV7Random(), me, types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&page), none, none, none).
			AddRow(types.NewIDV7Random(), other, types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&page), none, none, none).
			AddRow(taskComment, other, thread, none, types.NewNullIDV7FromIDV7(&tid), types.NewNullIDV7FromIDV7(&pid),
				types.NewNullIDV7FromIDV7(&parent)))
	// One comments.changed for the page, however many of its comments.
	m.broker.On("Publish", mock.Anything, broker.ChannelDocuments, mock.MatchedBy(func(msg *messages.DocumentEvent) bool {
		return msg.EventType == documents.EventCommentsChanged
	}), mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).
		Once()
	m.projects.On("PublishLive", mock.Anything, tx, pid, documents.EventTaskCommentReactionRemoved,
		mock.MatchedBy(func(data any) bool {
			raw, jsonErr := json.Marshal(data)
			require.NoError(t, jsonErr)
			var got map[string]any
			require.NoError(t, json.Unmarshal(raw, &got))
			return assert.Equal(t, map[string]any{
				"project": pid.String(), "task": tid.String(), "parent_task": parent.String(),
				"thread": thread.String(), "comment": taskComment.String(), "user": other.String(), "emoji": ":party:",
			}, got)
		})).Return(nil).Once()

	require.NoError(t, i.RemoveEmojiReactions(t.Context(), tx, ws, ":party:"))
}

func Test_Instance_DescribeTaskComment(t *testing.T) {
	tid := types.NewIDV7Random()
	i, m := getInstance(t)
	m.projects.On("GetTask", mock.Anything, tid, mock.Anything).
		Return(projects.Task{ID: tid, Number: 42, Name: "Ship it"}, nil)
	describe := func(reason, actor string) (notifications.EmailLine, bool) {
		data, err := json.Marshal(map[string]any{
			"project": types.NewIDV7Random(), "task": tid, "thread": types.NewIDV7Random(),
			"comment": types.NewIDV7Random(), "reason": reason,
		})
		require.NoError(t, err)
		return i.DescribeTaskComment(t.Context(), nil, notifications.Notification{Data: data}, actor,
			i18n.DefaultLocale)
	}

	line, ok := describe("mention", "Ada")
	require.True(t, ok)
	assert.Equal(t, "Ada mentioned you in a comment on #42 Ship it", line.Text)
	assert.Equal(t, "Ship it", line.Subject)
	assert.Equal(t, mailing.ItemComment, line.Kind)
	assert.Equal(t, "Projects", line.Place)

	line, ok = describe("assignee", "Ada")
	require.True(t, ok)
	assert.Equal(t, "Ada commented on #42 Ship it", line.Text)

	line, ok = describe("participant", "")
	require.True(t, ok)
	assert.Equal(t, "New comment on #42 Ship it", line.Text)

	_, ok = i.DescribeTaskComment(t.Context(), nil, notifications.Notification{Data: []byte(`{`)}, "Ada",
		i18n.DefaultLocale)
	assert.False(t, ok)
}

// expectTaskComment stages the read of comment `id` of `thread`, and
// returns its body.
func expectTaskComment(m mocks, id, thread types.IDV7, deleted pgtype.Timestamptz) types.IDV7 {
	body := types.NewIDV7Random()
	m.read.ExpectQuery("-- name: SelectComment").WithArgs(id).
		WillReturnRows(pgxmock.NewRows(commentColumns).
			AddRow(id, thread, body, types.NullIDV7{}, time.Now(), pgtype.Timestamptz{}, deleted))
	return body
}

// taskThreadRow is the row of a thread of `task` (a page's when invalid).
func taskThreadRow(id, ws types.IDV7, task types.NullIDV7) *pgxmock.Rows {
	doc := types.NullIDV7{}
	if !task.Valid {
		doc = types.NewNullIDV7FromIDV7(new(types.NewIDV7Random()))
	}
	return pgxmock.NewRows(threadColumns).AddRow(id, ws, doc, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{},
		time.Now(),
		pgtype.Timestamptz{}, types.NullIDV7{}, task, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Timestamptz{})
}
