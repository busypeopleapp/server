package projects_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/integrations"
	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
)

// commentCaller is who calls a task comment route.
type commentCaller struct {
	member, projectAdmin, workspaceAdmin, private, archived bool
}

func Test_Resource_TaskComments(t *testing.T) {
	wsID, pid, tid, uid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	task := projectsPkg.Task{ID: tid, Project: pid, Name: "Ship it"}
	content := json.RawMessage(
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Done"}]}]}`,
	)

	// setup stages the project and the task of a call by `c`.
	setup := func(t *testing.T, c commentCaller) (*projects.Resources, *mocks, workspace.AuthenticatedWorkspaceUser) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		ws.On("IsAdmin", mock.Anything, uid).Return(c.workspaceAdmin, nil).Maybe()
		p := projectsMocks.NewProject(t)
		var archivedAt *time.Time
		if c.archived {
			archivedAt = new(time.Now())
		}
		p.On("ArchivedAt").Return(archivedAt).Maybe()
		p.On("ID").Return(pid).Maybe()
		p.On("Workspace").Return(wsID).Maybe()
		p.On("Private").Return(c.private).Maybe()
		p.On("IsMember", mock.Anything, uid).Return(c.member || c.projectAdmin, nil).Maybe()
		p.On("IsAdmin", mock.Anything, uid).Return(c.projectAdmin, nil).Maybe()
		m.projects.On("Get", mock.Anything, pid).Return(p, nil)
		m.projects.On("GetTask", mock.Anything, tid).Return(task, nil).Maybe()
		in := workspace.AuthenticatedWorkspaceUser{}
		in.WorkspaceID, in.Workspace = wsID, ws
		in.User, in.Session = testhelpers.GetTestUser(t, uid), repository.Session{User: uid}
		return r, m, in
	}
	comment := func(author types.IDV7) docsModule.Comment {
		return docsModule.Comment{
			ID: types.NewIDV7Random(), Thread: types.NewIDV7Random(), Body: types.NewIDV7Random(),
			Author: types.NewNullIDV7FromIDV7(&author), CreatedAt: time.Now(),
		}
	}

	t.Run("anyone who sees a public project reads its threads", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{})
		status, activity := types.NewIDV7Random(), types.NewIDV7Random()
		c := comment(uid)
		c.Reactions = []docsModule.Reaction{{Emoji: "👍", Users: []types.IDV7{uid}}}
		m.documents.On("TaskThreads", mock.Anything, tid).Return([]docsModule.Thread{{
			ID: c.Thread, Task: types.NewNullIDV7FromIDV7(&tid), Comments: []docsModule.Comment{c},
			StatusChange: &docsModule.StatusChange{
				Activity: types.NewNullIDV7FromIDV7(&activity), Kind: docsModule.ChangeStatus,
				Status: types.NewNullIDV7FromIDV7(&status), Name: new("Doing"),
			},
		}}, nil).Once()
		m.documents.On("LatestContent", mock.Anything, c.Body).Return(content, nil).Once()

		resp, err := r.HandleGetTaskThreads(t.Context(), projects.TaskThreadsInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid,
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(projects.TaskThreadsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, tid, out.List[0].Task)
		require.NotNil(t, out.List[0].StatusChange)
		assert.Equal(t, "status", out.List[0].StatusChange.Kind)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&activity), out.List[0].StatusChange.Activity)
		assert.Equal(t, new("Doing"), out.List[0].StatusChange.Name)
		require.Len(t, out.List[0].Comments, 1)
		assert.JSONEq(t, string(content), string(out.List[0].Comments[0].Content))
		require.Len(t, out.List[0].Comments[0].Reactions, 1)
	})

	t.Run("threads read in Markdown on demand, mentions as x-busypeople: URIs", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{})
		live, deleted := comment(uid), comment(uid)
		deleted.Thread, deleted.DeletedAt = live.Thread, new(time.Now())
		mentioned := types.NewIDV7Random()
		body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[` +
			`{"type":"text","text":"Thanks "},{"type":"mention","attrs":{"kind":"member","id":"` + mentioned.String() +
			`"}},{"type":"text","text":", "},{"type":"text","marks":[{"type":"bold"}],"text":"done"}]}]}`)
		m.documents.On("TaskThreads", mock.Anything, tid).Return([]docsModule.Thread{{
			ID: live.Thread, Task: types.NewNullIDV7FromIDV7(&tid), Comments: []docsModule.Comment{live, deleted},
		}}, nil).Once()
		m.documents.On("MarkdownLinks", mock.Anything, wsID).
			Return(docsModule.LinkBase{Domain: "busypeople.test", Workspace: wsID, ImageWidths: true}, nil).Once()
		m.documents.On("LatestContent", mock.Anything, live.Body).Return(body, nil).Once()

		resp, err := r.HandleGetTaskThreads(t.Context(), projects.TaskThreadsInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, Markdown: true,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.TaskThreadsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		require.Len(t, out.List[0].Comments, 2)
		require.NotNil(t, out.List[0].Comments[0].Markdown)
		assert.Equal(t,
			"Thanks [@member](x-busypeople:member:busypeople.test:"+wsID.String()+":"+mentioned.String()+"), **done**",
			*out.List[0].Comments[0].Markdown,
		)
		assert.JSONEq(t, string(body), string(out.List[0].Comments[0].Content))
		assert.Nil(t, out.List[0].Comments[1].Markdown, "a deleted comment has no Markdown")
		assert.Nil(t, out.List[0].Comments[1].Content)
	})

	t.Run("without markdown, threads carry no Markdown", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{})
		c := comment(uid)
		m.documents.On("TaskThreads", mock.Anything, tid).Return([]docsModule.Thread{{
			ID: c.Thread, Task: types.NewNullIDV7FromIDV7(&tid), Comments: []docsModule.Comment{c},
		}}, nil).Once()
		m.documents.On("LatestContent", mock.Anything, c.Body).Return(content, nil).Once()

		resp, err := r.HandleGetTaskThreads(t.Context(), projects.TaskThreadsInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(projects.TaskThreadsOutput)
		require.True(t, ok)
		require.Len(t, out.List[0].Comments, 1)
		assert.Nil(t, out.List[0].Comments[0].Markdown)
		m.documents.AssertNotCalled(t, "MarkdownLinks", mock.Anything, mock.Anything)
	})

	t.Run("who does not see a private project gets a 404", func(t *testing.T) {
		r, _, in := setup(t, commentCaller{private: true})
		_, err := r.HandleGetTaskThreads(t.Context(), projects.TaskThreadsInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid,
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a non-member of a public project only reads", func(t *testing.T) {
		r, _, in := setup(t, commentCaller{})
		_, err := r.HandlePostTaskThread(t.Context(), projects.PostTaskThreadInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, Content: content,
		})
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("an archived project refuses comments", func(t *testing.T) {
		r, _, in := setup(t, commentCaller{member: true, archived: true})
		_, err := r.HandlePostTaskThread(t.Context(), projects.PostTaskThreadInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, Content: content,
		})
		requireRestError(t, err, resterrors.ProjectArchived)
	})

	t.Run("a member opens a thread on a status change", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{member: true})
		activity := types.NewIDV7Random()
		c := comment(uid)
		m.documents.On("CreateTaskThread", mock.Anything, mock.MatchedBy(func(p docsModule.CreateTaskThreadParams) bool {
			return p.Workspace == wsID && p.Task.ID == tid && p.Activity != nil && *p.Activity == activity &&
				p.Actor == uid && len(p.Body) == 1
		})).
			Return(docsModule.Thread{
				ID: c.Thread, Task: types.NewNullIDV7FromIDV7(&tid), Comments: []docsModule.Comment{c},
				StatusChange: &docsModule.StatusChange{
					Activity: types.NewNullIDV7FromIDV7(&activity), Kind: docsModule.ChangeComplete,
				},
			}, nil).
			Once()
		m.documents.On("LatestContent", mock.Anything, c.Body).Return(content, nil).Once()

		resp, err := r.HandlePostTaskThread(t.Context(), projects.PostTaskThreadInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, Activity: &activity, Content: content,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		out, ok := resp.Response.(projects.TaskThreadOutput)
		require.True(t, ok)
		assert.Equal(t, "complete", out.StatusChange.Kind)
		assert.Nil(t, out.StatusChange.Name, "the implicit todo status has no name")
	})

	t.Run("an invalid activity is a 422 on activity", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{workspaceAdmin: true})
		m.documents.On("CreateTaskThread", mock.Anything, mock.Anything).
			Return(docsModule.Thread{}, docsModule.ErrInvalidThreadActivity).Once()

		_, err := r.HandlePostTaskThread(t.Context(), projects.PostTaskThreadInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, Activity: new(types.NewIDV7Random()),
			Content: content,
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "activity")
	})

	t.Run("a reply in an unknown thread is a 404", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{member: true})
		thread := types.NewIDV7Random()
		m.documents.On("ReplyTask", mock.Anything, wsID, task, thread, mock.Anything, uid).
			Return(docsModule.Comment{}, docsModule.ErrNoSuchThread).Once()

		_, err := r.HandlePostTaskComment(t.Context(), projects.PostTaskCommentInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, ThreadID: thread, Content: content,
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a reply is written in Markdown", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{member: true})
		thread := types.NewIDV7Random()
		body := []docsModule.NewBlock{{BlockType: "paragraph", Content: json.RawMessage(`{"type":"paragraph"}`)}}
		m.documents.On("MarkdownBlocks", mock.Anything, wsID, "Done, see #12").Return(body, nil).Once()
		m.documents.On("ReplyTask", mock.Anything, wsID, task, thread, body, uid).
			Return(docsModule.Comment{}, docsModule.ErrNoSuchThread).Once()

		_, err := r.HandlePostTaskComment(t.Context(), projects.PostTaskCommentInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, ThreadID: thread, Markdown: "Done, see #12",
		})
		requireRestError(t, err, resterrors.NotFound)
	})

	t.Run("a comment of too much Markdown is a 422", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{member: true})
		m.documents.On("MarkdownBlocks", mock.Anything, wsID, "long").
			Return(nil, docsModule.ErrInvalidImport).Once()

		_, err := r.HandlePostTaskThread(t.Context(), projects.PostTaskThreadInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, Markdown: "long",
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "markdown")
	})

	t.Run("only its author edits a comment", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{projectAdmin: true, workspaceAdmin: true})
		c := comment(types.NewIDV7Random())
		m.documents.On("TaskComment", mock.Anything, task, c.ID).Return(c, nil).Once()

		_, err := r.HandlePatchTaskComment(t.Context(), projects.PatchTaskCommentInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, CommentID: c.ID, Content: content,
		})
		requireRestError(t, err, resterrors.Forbidden)
	})

	t.Run("its author edits a comment", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{member: true})
		c := comment(uid)
		m.documents.On("TaskComment", mock.Anything, task, c.ID).Return(c, nil).Twice()
		m.documents.On("EditComment", mock.Anything, wsID, c, mock.Anything, new(uid)).Return(nil).Once()
		m.documents.On("LatestContent", mock.Anything, c.Body).Return(content, nil).Once()

		resp, err := r.HandlePatchTaskComment(t.Context(), projects.PatchTaskCommentInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, CommentID: c.ID, Content: content,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	for name, tc := range map[string]struct {
		caller commentCaller
		author bool
		ok     bool
	}{
		"its author deletes a comment":                    {caller: commentCaller{member: true}, author: true, ok: true},
		"a project admin deletes another's comment":       {caller: commentCaller{projectAdmin: true}, ok: true},
		"a workspace admin deletes another's comment":     {caller: commentCaller{workspaceAdmin: true}, ok: true},
		"a member does not delete another's comment":      {caller: commentCaller{member: true}},
		"a non-member does not delete their own any more": {caller: commentCaller{}, author: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, m, in := setup(t, tc.caller)
			author := types.NewIDV7Random()
			if tc.author {
				author = uid
			}
			c := comment(author)
			m.documents.On("TaskComment", mock.Anything, task, c.ID).Return(c, nil).Maybe()
			if tc.ok {
				m.documents.On("DeleteComment", mock.Anything, wsID, c).Return(nil).Once()
			}

			_, err := r.HandleDeleteTaskComment(t.Context(), projects.TaskCommentInput{
				AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, CommentID: c.ID,
			})
			if tc.ok {
				require.NoError(t, err)
				return
			}
			requireRestError(t, err, resterrors.Forbidden)
		})
	}

	t.Run("an integration deletes its own comments only, even as a project admin", func(t *testing.T) {
		ctx := integrations.WithAccess(t.Context(), integrations.Access{})
		remove := func(author types.IDV7) error {
			r, m, in := setup(t, commentCaller{member: true, projectAdmin: true})
			c := comment(author)
			m.documents.On("TaskComment", mock.Anything, task, c.ID).Return(c, nil).Once()
			m.documents.On("DeleteComment", mock.Anything, wsID, c).Return(nil).Maybe()
			_, err := r.HandleDeleteTaskComment(ctx, projects.TaskCommentInput{
				AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, CommentID: c.ID,
			})
			return err
		}
		require.NoError(t, remove(uid))
		requireRestError(t, remove(types.NewIDV7Random()), resterrors.Forbidden)
	})

	t.Run("reactions are added and removed; a wrong emoji is a 422, too many a 409", func(t *testing.T) {
		r, m, in := setup(t, commentCaller{member: true})
		c := comment(types.NewIDV7Random())
		m.documents.On("TaskComment", mock.Anything, task, c.ID).Return(c, nil)
		react := projects.TaskCommentReactionInput{
			AuthenticatedWorkspaceUser: in, ID: pid, TaskID: tid, CommentID: c.ID, Emoji: "👍",
		}
		m.documents.On("AddCommentReaction", mock.Anything, wsID, c, "👍", uid).Return(nil).Once()
		_, err := r.HandlePutTaskCommentReaction(t.Context(), react)
		require.NoError(t, err)

		m.documents.On("RemoveCommentReaction", mock.Anything, wsID, c, "👍", uid).Return(nil).Once()
		_, err = r.HandleDeleteTaskCommentReaction(t.Context(), react)
		require.NoError(t, err)

		react.Emoji = "ok"
		m.documents.On("AddCommentReaction", mock.Anything, wsID, c, "ok", uid).
			Return(docsModule.ErrInvalidEmoji).Once()
		_, err = r.HandlePutTaskCommentReaction(t.Context(), react)
		requireRestError(t, err, resterrors.InvalidRequest)

		react.Emoji = "🎉"
		m.documents.On("AddCommentReaction", mock.Anything, wsID, c, "🎉", uid).
			Return(docsModule.ErrTooManyReactions).Once()
		_, err = r.HandlePutTaskCommentReaction(t.Context(), react)
		requireRestError(t, err, resterrors.Conflict)
	})
}
