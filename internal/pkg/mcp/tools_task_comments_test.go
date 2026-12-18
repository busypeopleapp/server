package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// commented is a task of a project, and someone else than the test user.
type commented struct {
	projectID, taskID, other types.IDV7
	task                     projects.Task
}

func newCommented() commented {
	c := commented{projectID: types.NewIDV7Random(), taskID: types.NewIDV7Random(), other: types.NewIDV7Random()}
	c.task = projects.Task{ID: c.taskID, Number: 3, Project: c.projectID, Name: "Ship it"}
	return c
}

// visible lets the task be found, in a project of the members given.
func (c commented) visible(t testing.TB, m *mocks, archived bool, members ...types.IDV7) *projectsMocks.Project {
	t.Helper()
	p := testProject(t, c.projectID, archived, members...)
	m.projects.On("VisibleTask", mock.Anything, mock.Anything, mock.Anything, c.taskID).
		Return(p, c.task, nil).Once()
	return p
}

// comment is a comment of the task by an author.
func (c commented) comment(author types.IDV7) documents.Comment {
	return documents.Comment{
		ID: types.NewIDV7Random(), Thread: types.NewIDV7Random(), Body: types.NewIDV7Random(),
		Author: types.NewNullIDV7FromIDV7(&author), CreatedAt: time.Now(),
	}
}

// expectContent answers a comment body's content and the link base.
func expectContent(m *mocks, body types.IDV7, text string) {
	m.documents.On("LatestContent", mock.Anything, body).Return(json.RawMessage(
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"`+text+`"}]}]}`,
	), nil).Once()
}

// expectLinks answers the link base, once per call writing Markdown.
func expectLinks(m *mocks, times int) {
	m.documents.On("LinkBase", mock.Anything, mock.Anything).
		Return(documents.LinkBase{Domain: "example"}, nil).Times(times)
}

func Test_ListTaskComments(t *testing.T) {
	h, m := getHandler(t)
	m.expectCaller(t, false, mcp.ScopeRead)
	m.expectToolCall()
	m.expectNicknames(false)
	c := newCommented()
	c.visible(t, m, false)
	m.users.On("Get", mock.Anything, c.other).Return(nil, errors.New("gone")).Maybe()

	first, reply := c.comment(c.other), c.comment(userID)
	first.DeletedAt = new(time.Now())
	reply.Thread = first.Thread
	reply.ViaApp = &viaapp.Mark{Name: "Claude"}
	reply.EditedAt = new(time.Now())
	plain := c.comment(userID)
	m.documents.On("TaskThreads", mock.Anything, c.taskID).Return([]documents.Thread{
		{
			ID: first.Thread, CreatedBy: first.Author, CreatedAt: first.CreatedAt,
			StatusChange: &documents.StatusChange{Kind: documents.ChangeStatus, Name: new("Done")},
			Comments:     []documents.Comment{first, reply},
		},
		{
			ID: plain.Thread, CreatedBy: plain.Author, CreatedAt: plain.CreatedAt,
			StatusChange: &documents.StatusChange{Kind: documents.ChangeReopen},
			Comments:     []documents.Comment{plain},
		},
	}, nil).Once()
	expectLinks(m, 1)
	expectContent(m, reply.Body, "Shipped")
	expectContent(m, plain.Body, "Reopened")

	var out mcp.ListTaskCommentsOutput
	res := call(t, h, "list_task_comments", map[string]any{"task": c.taskID.String()}, &out)
	require.False(t, res.IsError, toolText(res))
	require.Len(t, out.Threads, 2)

	th := out.Threads[0]
	assert.Equal(t, &mcp.ThreadStatusChange{Kind: "status", Status: "Done"}, th.StatusChange)
	require.Len(t, th.Comments, 2)
	assert.True(t, th.Comments[0].Deleted)
	assert.Empty(t, th.Comments[0].Text, "a deleted comment has no text")
	assert.Equal(t, c.other.String(), th.Comments[0].Author.ID)
	assert.Equal(t, "Shipped", th.Comments[1].Text)
	assert.Equal(t, "Claude", th.Comments[1].ViaApp)
	assert.Equal(t, "Ada Lovelace", th.Comments[1].Author.Name)
	assert.NotNil(t, th.Comments[1].EditedAt)
	assert.Equal(t, first.Thread.String(), th.Comments[1].Thread)

	assert.Equal(t, &mcp.ThreadStatusChange{Kind: "reopen", Status: "todo"}, out.Threads[1].StatusChange)
	assert.Equal(t, "Reopened", out.Threads[1].Comments[0].Text)
}

func Test_CommentTask(t *testing.T) {
	c := newCommented()

	t.Run("opens a plain thread, marked with the app", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		c.visible(t, m, false, userID)
		expectLinks(m, 2)
		created := c.comment(userID)
		created.ViaApp = &viaapp.Mark{Name: "Claude"}
		var mark *viaapp.Mark
		m.documents.On("CreateTaskThread", mock.MatchedBy(func(ctx context.Context) bool {
			mark = viaapp.FromContext(ctx)
			return true
		}), mock.MatchedBy(func(p documents.CreateTaskThreadParams) bool {
			return p.Task.ID == c.taskID && p.Activity == nil && p.Actor == userID && len(p.Body) == 1
		})).Return(documents.Thread{ID: created.Thread, Comments: []documents.Comment{created}}, nil).Once()
		expectContent(m, created.Body, "Looking into it")

		var out mcp.TaskComment
		res := call(t, h, "comment_task", map[string]any{"task": c.taskID.String(), "comment": "Looking into it"}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, created.ID.String(), out.ID)
		assert.Equal(t, "Looking into it", out.Text)
		assert.Equal(t, "Claude", out.ViaApp)
		require.NotNil(t, mark)
		assert.Equal(t, "Claude", mark.Name)
	})

	for name, tc := range map[string]struct {
		archived bool
		members  []types.IDV7
		comment  string
		want     string
	}{
		"not a member":     {members: nil, comment: "Hi", want: "only members"},
		"archived project": {archived: true, members: []types.IDV7{userID}, comment: "Hi", want: "archived"},
		"empty comment":    {members: []types.IDV7{userID}, comment: "  ", want: "empty"},
	} {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			c.visible(t, m, tc.archived, tc.members...)
			res := call(t, h, "comment_task", map[string]any{"task": c.taskID.String(), "comment": tc.comment}, nil)
			require.True(t, res.IsError)
			assert.Contains(t, toolText(res), tc.want)
			m.documents.AssertNotCalled(t, "CreateTaskThread", mock.Anything, mock.Anything)
		})
	}
}

func Test_ReplyTaskComment(t *testing.T) {
	c := newCommented()
	thread := types.NewIDV7Random()

	t.Run("replies in the thread", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		c.visible(t, m, false, userID)
		expectLinks(m, 2)
		reply := c.comment(userID)
		reply.Thread = thread
		m.documents.On("ReplyTask", mock.Anything, mock.Anything, c.task, thread, mock.Anything, userID).
			Return(reply, nil).Once()
		expectContent(m, reply.Body, "Agreed")

		var out mcp.TaskComment
		res := call(t, h, "reply_task_comment", map[string]any{
			"task": c.taskID.String(), "thread": thread.String(), "comment": "Agreed",
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, thread.String(), out.Thread)
		assert.Equal(t, "Agreed", out.Text)
	})

	t.Run("a thread of another task", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		c.visible(t, m, false, userID)
		expectLinks(m, 1)
		m.documents.On("ReplyTask", mock.Anything, mock.Anything, c.task, thread, mock.Anything, userID).
			Return(documents.Comment{}, documents.ErrNoSuchThread).Once()
		res := call(t, h, "reply_task_comment", map[string]any{
			"task": c.taskID.String(), "thread": thread.String(), "comment": "Agreed",
		}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such thread")
	})
}

func Test_EditTaskComment(t *testing.T) {
	c := newCommented()

	t.Run("the author edits", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		m.expectNicknames(false)
		c.visible(t, m, false, userID)
		own := c.comment(userID)
		m.documents.On("TaskComment", mock.Anything, c.task, own.ID).Return(own, nil).Once()
		expectLinks(m, 2)
		m.documents.On("EditComment", mock.Anything, mock.Anything, own, mock.Anything, new(userID)).
			Return(nil).Once()
		edited := own
		edited.EditedAt, edited.EditedViaApp = new(time.Now()), &viaapp.Mark{Name: "Claude"}
		m.documents.On("TaskComment", mock.Anything, c.task, own.ID).Return(edited, nil).Once()
		expectContent(m, own.Body, "Fixed")

		var out mcp.TaskComment
		res := call(t, h, "edit_task_comment", map[string]any{
			"task": c.taskID.String(), "comment_id": own.ID.String(), "comment": "Fixed",
		}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "Fixed", out.Text)
		assert.Equal(t, "Claude", out.EditedViaApp)
		assert.NotNil(t, out.EditedAt)
	})

	t.Run("not someone else's", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, true, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		c.visible(t, m, false, userID)
		theirs := c.comment(c.other)
		m.documents.On("TaskComment", mock.Anything, c.task, theirs.ID).Return(theirs, nil).Once()
		res := call(t, h, "edit_task_comment", map[string]any{
			"task": c.taskID.String(), "comment_id": theirs.ID.String(), "comment": "Fixed",
		}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "only its author")
	})

	t.Run("an unknown or deleted comment", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
		m.expectToolCall()
		c.visible(t, m, false, userID)
		id := types.NewIDV7Random()
		m.documents.On("TaskComment", mock.Anything, c.task, id).
			Return(documents.Comment{}, documents.ErrNoSuchComment).Once()
		res := call(t, h, "edit_task_comment", map[string]any{
			"task": c.taskID.String(), "comment_id": id.String(), "comment": "Fixed",
		}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "no such comment")
	})
}

func Test_DeleteTaskComment(t *testing.T) {
	c := newCommented()

	for name, tc := range map[string]struct {
		own, projectAdmin, workspaceAdmin, deleted bool
	}{
		"the author":                {own: true, deleted: true},
		"a project admin":           {projectAdmin: true, deleted: true},
		"a workspace admin":         {workspaceAdmin: true, deleted: true},
		"another member, not admin": {},
	} {
		t.Run(name, func(t *testing.T) {
			h, m := getHandler(t)
			m.expectCaller(t, tc.workspaceAdmin, mcp.ScopeRead, mcp.ScopeWrite)
			m.expectToolCall()
			p := c.visible(t, m, false, userID)
			p.On("IsAdmin", mock.Anything, userID).Return(tc.projectAdmin, nil).Maybe()
			author := c.other
			if tc.own {
				author = userID
			}
			cm := c.comment(author)
			m.documents.On("TaskComment", mock.Anything, c.task, cm.ID).Return(cm, nil).Once()
			if tc.deleted {
				m.documents.On("DeleteComment", mock.Anything, mock.Anything, cm).Return(nil).Once()
			}

			var out mcp.DeleteTaskCommentOutput
			res := call(t, h, "delete_task_comment", map[string]any{
				"task": c.taskID.String(), "comment_id": cm.ID.String(),
			}, &out)
			if !tc.deleted {
				require.True(t, res.IsError)
				assert.Contains(t, toolText(res), "only its author, a project admin or a workspace admin")
				return
			}
			require.False(t, res.IsError, toolText(res))
			assert.True(t, out.Deleted)
		})
	}
}
