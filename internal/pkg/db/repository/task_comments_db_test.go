package repository_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

const (
	taskCommentsMigration  = "20261204074617_add_task_comments_and_comment_reactions.sql"
	commentBodiesMigration = "20261204083816_delete_comment_bodies_with_their_comments.sql"
)

func TestTaskComments_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, taskCommentsMigration, commentBodiesMigration)
	s := seed{t, tx}
	q := repository.New(tx)
	ctx := t.Context()
	me, assignee, outsider := s.user(), s.user(), s.user()
	ws := s.workspace(me, assignee, outsider)
	p := s.project(ws, "Release", false, me, assignee)
	task := types.NewIDV7Random()
	s.exec(`INSERT INTO tasks (id, project, workspace, number, name, position, assignee, created_by)
		VALUES ($1, $2, $3, 1, 'Ship it', 0, $4, $5)`, task, p, ws, assignee, me)
	page := types.NewIDV7Random()
	s.exec(`INSERT INTO documents (id, name, workspace, profile) VALUES ($1, 'Spec', $2, 'page')`, page, ws)

	// fails runs a statement that must fail, in a savepoint.
	fails := func(sql string, args ...any) {
		t.Helper()
		sp, err := tx.Begin(ctx)
		require.NoError(t, err)
		_, err = sp.Exec(ctx, sql, args...)
		require.Error(t, err, sql)
		require.NoError(t, sp.Rollback(ctx))
	}
	commentBodies := map[types.IDV7]types.IDV7{}
	// comment adds a comment by `author` to `thread`, deleted when asked.
	comment := func(thread, author types.IDV7, deleted bool) types.IDV7 {
		t.Helper()
		body := types.NewIDV7Random()
		s.exec(`INSERT INTO documents (id, name, workspace, profile) VALUES ($1, 'comment', $2, 'comment')`, body, ws)
		c, err := q.InsertComment(ctx, &repository.InsertCommentParams{
			Thread: thread, Body: body, Author: types.NewNullIDV7FromIDV7(&author),
		})
		require.NoError(t, err)
		commentBodies[c.ID] = body
		if deleted {
			s.exec(`UPDATE documents_comments SET deleted_at = NOW() WHERE id = $1`, c.ID)
		}
		return c.ID
	}
	// bodies counts the body documents left of comments, deleted or not.
	bodies := func(comments ...types.IDV7) int {
		t.Helper()
		ids := make([]types.IDV7, 0, len(comments))
		for _, c := range comments {
			ids = append(ids, commentBodies[c])
		}
		var n int
		require.NoError(t, tx.QueryRow(ctx, `SELECT COUNT(1) FROM documents WHERE id = ANY($1)`, ids).Scan(&n))
		return n
	}
	thread := func(change bool) types.IDV7 {
		t.Helper()
		params := &repository.InsertTaskThreadParams{
			Workspace: ws,
			Task:      task,
			CreatedBy: types.NewNullIDV7FromIDV7(&me),
		}
		if change {
			params.ChangeKind = db.FromString("complete")
		}
		th, err := q.InsertTaskThread(ctx, params)
		require.NoError(t, err)
		assert.False(t, th.Document.Valid)
		return th.ID
	}
	commentsCount := func() int64 {
		t.Helper()
		got, err := q.SelectTaskByID(ctx, task)
		require.NoError(t, err)
		count, err := q.CountTaskComments(ctx, task)
		require.NoError(t, err)
		assert.Equal(t, count, got.CommentsCount, "the task and the count agree")
		return count
	}

	t.Run("a thread is on a page or on a task, never both nor neither", func(*testing.T) {
		fails(`INSERT INTO documents_threads (workspace, document, task) VALUES ($1, $2, $3)`, ws, page, task)
		fails(`INSERT INTO documents_threads (workspace) VALUES ($1)`, ws)
		s.exec(`INSERT INTO documents_threads (workspace, document) VALUES ($1, $2)`, ws, page)
	})

	t.Run("a status change is a task thread's, with a known kind", func(*testing.T) {
		fails(`INSERT INTO documents_threads (workspace, document, change_kind) VALUES ($1, $2, 'complete')`, ws, page)
		fails(`INSERT INTO documents_threads (workspace, task, change_kind) VALUES ($1, $2, 'rename')`, ws, task)
		fails(`INSERT INTO documents_threads (workspace, task, change_status_name) VALUES ($1, $2, 'Doing')`, ws, task)
		s.exec(`INSERT INTO documents_threads (workspace, task, change_kind) VALUES ($1, $2, 'complete')`, ws, task)
	})

	s.exec(`DELETE FROM documents_threads WHERE task = $1`, task)

	t.Run("the count is of the comments not deleted, replies included", func(t *testing.T) {
		assert.Equal(t, int64(0), commentsCount())
		a := thread(false)
		comment(a, me, false)
		comment(a, assignee, false)
		comment(a, me, true)
		b := thread(false)
		comment(b, me, true)
		assert.Equal(t, int64(2), commentsCount())

		live, err := q.CountThreadLiveComments(ctx, b)
		require.NoError(t, err)
		assert.Zero(t, live)
		require.NoError(t, q.DeleteThread(ctx, b))
		assert.Equal(t, int64(2), commentsCount())
	})

	t.Run("an activity links to its thread once, and loses it with the thread", func(t *testing.T) {
		a, err := q.InsertProjectActivity(ctx, &repository.InsertProjectActivityParams{
			User: me, Project: p, Subject: repository.ProjectActivitySubjectTask, SubjectID: task,
			Action: repository.ProjectActivityActionComplete,
		})
		require.NoError(t, err)
		th := thread(true)
		n, err := q.SetActivityThread(ctx, &repository.SetActivityThreadParams{ID: a.ID, Thread: th})
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		n, err = q.SetActivityThread(ctx, &repository.SetActivityThreadParams{ID: a.ID, Thread: thread(false)})
		require.NoError(t, err)
		assert.Zero(t, n, "already linked")

		comment(th, me, false)
		threads, err := q.SelectTaskThreads(ctx, task)
		require.NoError(t, err)
		var linked bool
		for _, r := range threads {
			if r.DocumentsThread.ID == th {
				linked = r.ChangeActivity.Valid && r.ChangeActivity.IDV7 == a.ID
			}
		}
		assert.True(t, linked, "the thread reads its activity")

		require.NoError(t, q.DeleteThread(ctx, th))
		got, err := q.SelectActivityForThread(ctx, a.ID)
		require.NoError(t, err)
		assert.False(t, got.Thread.Valid, "set to null with its thread")
	})

	t.Run("a comment notifies the assignee, the creator and the participants, among the members", func(t *testing.T) {
		th := thread(false)
		comment(th, outsider, false)
		rows, err := q.SelectTaskCommentNotified(
			ctx,
			&repository.SelectTaskCommentNotifiedParams{Task: task, Thread: th},
		)
		require.NoError(t, err)
		reasons := map[string][]types.IDV7{}
		for _, r := range rows {
			reasons[r.Reason] = append(reasons[r.Reason], r.User)
		}
		assert.Equal(t, []types.IDV7{assignee}, reasons["assignee"])
		assert.Equal(t, []types.IDV7{me}, reasons["creator"])
		assert.ElementsMatch(t, []types.IDV7{me, outsider}, reasons["participant"])

		audience, err := q.SelectTaskCommentAudienceAmong(ctx, &repository.SelectTaskCommentAudienceAmongParams{
			Project: p, Users: []types.IDV7{me, assignee, outsider},
		})
		require.NoError(t, err)
		assert.ElementsMatch(t, []types.IDV7{me, assignee}, audience, "not a member of the project")
	})

	t.Run("reactions are one per member and emoji, and go with their comment", func(t *testing.T) {
		th := thread(false)
		c := comment(th, me, false)
		for k, r := range []struct {
			user  types.IDV7
			emoji string
			added int64
		}{{me, "👍", 1}, {assignee, "👍", 1}, {me, "👍", 0}, {me, "🎉", 1}} {
			n, err := q.InsertCommentReaction(ctx, &repository.InsertCommentReactionParams{
				Comment: c, UserID: r.user, Emoji: r.emoji,
			})
			require.NoError(t, err)
			assert.Equal(t, r.added, n)
			// One transaction has one NOW(): space the reactions out as
			// requests would.
			s.exec(`UPDATE documents_comments_reactions SET created_at = NOW() + $4 * INTERVAL '1 second'
				WHERE comment = $1 AND "user" = $2 AND emoji = $3 AND $5`, c, r.user, r.emoji, k, n == 1)
		}
		emojis, err := q.SelectCommentEmojis(ctx, &repository.SelectCommentEmojisParams{Comment: c, Emoji: "🎉"})
		require.NoError(t, err)
		assert.Equal(t, int64(2), emojis.Emojis)
		assert.True(t, emojis.Present)

		rows, err := q.SelectCommentsReactions(ctx, []types.IDV7{c})
		require.NoError(t, err)
		require.Len(t, rows, 2)
		assert.Equal(t, "👍", rows[0].Emoji)
		assert.Equal(t, []types.IDV7{me, assignee}, rows[0].Users, "earliest first")
		assert.Equal(t, "🎉", rows[1].Emoji)

		require.NoError(t, q.DeleteThread(ctx, th))
		var left int
		require.NoError(t, tx.QueryRow(context.Background(),
			`SELECT COUNT(1) FROM documents_comments_reactions WHERE comment = $1`, c).Scan(&left))
		assert.Zero(t, left)
	})

	t.Run("a comment's body goes with it, however it is deleted", func(t *testing.T) {
		pageThread := types.NewIDV7Random()
		s.exec(`INSERT INTO documents_threads (id, workspace, document) VALUES ($1, $2, $3)`, pageThread, ws, page)
		onPage := comment(pageThread, me, false)
		gone := comment(thread(false), me, false)
		onTask := comment(thread(false), me, true)
		require.Positive(t, bodies(gone, onTask, onPage))

		s.exec(`DELETE FROM documents_comments WHERE id = $1`, gone)
		assert.Zero(t, bodies(gone), "the comment deleted")

		s.exec(`DELETE FROM tasks WHERE id = $1`, task)
		threads, err := q.SelectTaskThreads(ctx, task)
		require.NoError(t, err)
		assert.Empty(t, threads, "a task's threads go with it")
		assert.Zero(t, bodies(onTask), "the task deleted, a deleted comment's included")

		s.exec(`DELETE FROM documents WHERE id = $1`, page)
		assert.Zero(t, bodies(onPage), "the page deleted")
	})
}
