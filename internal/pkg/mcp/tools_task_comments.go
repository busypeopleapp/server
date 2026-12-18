package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/projects"
)

// ListTaskCommentsInput designates a task's comments.
type ListTaskCommentsInput struct {
	Task string `json:"task" jsonschema:"the task's id or number, like #123"`
}

// ListTaskCommentsOutput are the comment threads of a task.
type ListTaskCommentsOutput struct {
	Threads []TaskThread `json:"threads" jsonschema:"oldest first"`
}

// TaskThread is a comment thread of a task: its first comment and the
// replies to it.
type TaskThread struct {
	ID           string              `json:"id"`
	OpenedBy     *UserRef            `json:"opened_by,omitempty"     jsonschema:"who opened it; absent once their account is deleted"`
	OpenedAt     time.Time           `json:"opened_at"`
	StatusChange *ThreadStatusChange `json:"status_change,omitempty" jsonschema:"the change of status the thread comments on, if any"`
	Comments     []TaskComment       `json:"comments"                jsonschema:"oldest first: the first comment, then the replies"`
}

// ThreadStatusChange is the change of status a thread comments on.
type ThreadStatusChange struct {
	Kind   string `json:"kind"   jsonschema:"status, complete, reopen, archive or unarchive"`
	Status string `json:"status" jsonschema:"the task's status right after the change, by its name then; todo for no status"`
}

// TaskComment is a comment of a task.
type TaskComment struct {
	ID           string     `json:"id"`
	Thread       string     `json:"thread"`
	Author       *UserRef   `json:"author,omitempty"         jsonschema:"absent once their account is deleted"`
	Text         string     `json:"text,omitempty"           jsonschema:"the comment, in Markdown; absent when deleted"`
	CreatedAt    time.Time  `json:"created_at"`
	EditedAt     *time.Time `json:"edited_at,omitempty"`
	Deleted      bool       `json:"deleted,omitempty"        jsonschema:"a deleted first comment, kept while replies remain"`
	ViaApp       string     `json:"via_app,omitempty"        jsonschema:"the AI app it was written with, if any"`
	EditedViaApp string     `json:"edited_via_app,omitempty" jsonschema:"the AI app of its latest edit, if any"`
}

// CommentTaskInput is a comment opening a thread on a task.
type CommentTaskInput struct {
	Task    string `json:"task"    jsonschema:"the task's id or number, like #123"`
	Comment string `json:"comment" jsonschema:"the comment, in rich Markdown (paragraphs, lists, quotes, code blocks, mentions, links and text marks; no headings or tables)"`
}

// ReplyTaskCommentInput is a reply in a thread of a task.
type ReplyTaskCommentInput struct {
	Task    string `json:"task"    jsonschema:"the task's id or number, like #123"`
	Thread  string `json:"thread"  jsonschema:"the id of the thread to reply in, from list_task_comments"`
	Comment string `json:"comment" jsonschema:"the reply, in rich Markdown (paragraphs, lists, quotes, code blocks, mentions, links and text marks; no headings or tables)"`
}

// EditTaskCommentInput replaces the text of a comment of a task.
type EditTaskCommentInput struct {
	Task      string `json:"task"       jsonschema:"the task's id or number, like #123"`
	CommentID string `json:"comment_id" jsonschema:"the comment's id, from list_task_comments"`
	Comment   string `json:"comment"    jsonschema:"the new text, in rich Markdown (paragraphs, lists, quotes, code blocks, mentions, links and text marks; no headings or tables)"`
}

// DeleteTaskCommentInput designates a comment of a task to delete.
type DeleteTaskCommentInput struct {
	Task      string `json:"task"       jsonschema:"the task's id or number, like #123"`
	CommentID string `json:"comment_id" jsonschema:"the comment's id, from list_task_comments"`
}

// DeleteTaskCommentOutput tells a comment was deleted.
type DeleteTaskCommentOutput struct {
	Deleted bool `json:"deleted"`
}

// registerTaskCommentTools adds the tools on the comments of tasks.
func (h *Handler) registerTaskCommentTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:  "list_task_comments",
		title: "List a task's comments",
		description: "Lists the comment threads of a task (a sub-task's are its own), oldest first: each " +
			"thread's first comment and its replies, in Markdown, and the change of status a thread " +
			"comments on, if any. A deleted first comment is kept, without text, while replies remain.",
	}, h.listTaskComments)
	addTool(h, full, read, toolSpec{
		name:  "comment_task",
		title: "Comment on a task",
		description: "Comments on a task: opens a new thread with the comment. To answer a comment, " +
			"use reply_task_comment instead. The people the comment concerns are notified.",
		write: true,
	}, h.commentTask)
	addTool(h, full, read, toolSpec{
		name:  "reply_task_comment",
		title: "Reply to a task comment",
		description: "Replies in a comment thread of a task, found with list_task_comments. Threads have " +
			"one level of replies. The people the reply concerns are notified.",
		write: true,
	}, h.replyTaskComment)
	addTool(h, full, read, toolSpec{
		name:  "edit_task_comment",
		title: "Edit a task comment",
		description: "Replaces the text of a comment of a task. Only its author can edit it; the " +
			"previous text is not kept.",
		write:       true,
		destructive: true,
	}, h.editTaskComment)
	addTool(h, full, read, toolSpec{
		name:  "delete_task_comment",
		title: "Delete a task comment",
		description: "Deletes a comment of a task: its author, a project admin or a workspace admin can. " +
			"A thread without any comment left disappears.",
		write:       true,
		destructive: true,
	}, h.deleteTaskComment)
}

func (h *Handler) listTaskComments(
	ctx context.Context,
	c *Caller,
	in ListTaskCommentsInput,
) (ListTaskCommentsOutput, *oauth.Target, error) {
	_, t, err := h.visibleTask(ctx, c, in.Task)
	if err != nil {
		return ListTaskCommentsOutput{}, nil, err
	}
	threads, err := h.documents.TaskThreads(ctx, t.ID)
	if err != nil {
		return ListTaskCommentsOutput{}, nil, fmt.Errorf("failed to list the task's threads: %w", err)
	}
	w, err := h.newCommentWriter(ctx, c)
	if err != nil {
		return ListTaskCommentsOutput{}, nil, err
	}
	out := ListTaskCommentsOutput{Threads: make([]TaskThread, 0, len(threads))}
	for _, th := range threads {
		thread := TaskThread{
			ID: th.ID.String(), OpenedBy: w.people.refNull(ctx, th.CreatedBy), OpenedAt: th.CreatedAt,
			StatusChange: threadStatusChange(th.StatusChange),
			Comments:     make([]TaskComment, 0, len(th.Comments)),
		}
		for _, cm := range th.Comments {
			comment, cerr := w.comment(ctx, cm)
			if cerr != nil {
				return ListTaskCommentsOutput{}, nil, cerr
			}
			thread.Comments = append(thread.Comments, comment)
		}
		out.Threads = append(out.Threads, thread)
	}
	return out, taskTarget(t), nil
}

func (h *Handler) commentTask(ctx context.Context, c *Caller, in CommentTaskInput) (TaskComment, *oauth.Target, error) {
	t, body, err := h.commentedTask(ctx, c, in.Task, in.Comment)
	if err != nil {
		return TaskComment{}, nil, err
	}
	th, err := h.documents.CreateTaskThread(ctx, documents.CreateTaskThreadParams{
		Workspace: c.Workspace.ID(), Task: t, Body: body, Actor: c.User.ID(),
	})
	if err != nil {
		return TaskComment{}, nil, taskCommentError(err)
	}
	if len(th.Comments) == 0 {
		return TaskComment{}, nil, errors.New("the new thread has no comment")
	}
	out, err := h.taskCommentOut(ctx, c, th.Comments[0])
	if err != nil {
		return TaskComment{}, nil, err
	}
	return out, taskTarget(t), nil
}

func (h *Handler) replyTaskComment(
	ctx context.Context,
	c *Caller,
	in ReplyTaskCommentInput,
) (TaskComment, *oauth.Target, error) {
	thread, err := parseID("thread", in.Thread)
	if err != nil {
		return TaskComment{}, nil, err
	}
	t, body, err := h.commentedTask(ctx, c, in.Task, in.Comment)
	if err != nil {
		return TaskComment{}, nil, err
	}
	cm, err := h.documents.ReplyTask(ctx, c.Workspace.ID(), t, thread, body, c.User.ID())
	if err != nil {
		return TaskComment{}, nil, taskCommentError(err)
	}
	out, err := h.taskCommentOut(ctx, c, cm)
	if err != nil {
		return TaskComment{}, nil, err
	}
	return out, taskTarget(t), nil
}

func (h *Handler) editTaskComment(
	ctx context.Context,
	c *Caller,
	in EditTaskCommentInput,
) (TaskComment, *oauth.Target, error) {
	_, t, cm, err := h.changedTaskComment(ctx, c, in.Task, in.CommentID)
	if err != nil {
		return TaskComment{}, nil, err
	}
	if !cm.Author.Valid || cm.Author.IDV7 != c.User.ID() {
		return TaskComment{}, nil, Denied("only its author can edit a comment")
	}
	body, err := h.commentBody(ctx, c, in.Comment)
	if err != nil {
		return TaskComment{}, nil, err
	}
	if err = h.documents.EditComment(ctx, c.Workspace.ID(), cm, body, new(c.User.ID())); err != nil {
		return TaskComment{}, nil, taskCommentError(err)
	}
	if cm, err = h.documents.TaskComment(ctx, t, cm.ID); err != nil {
		return TaskComment{}, nil, taskCommentError(err)
	}
	out, err := h.taskCommentOut(ctx, c, cm)
	if err != nil {
		return TaskComment{}, nil, err
	}
	return out, taskTarget(t), nil
}

func (h *Handler) deleteTaskComment(
	ctx context.Context,
	c *Caller,
	in DeleteTaskCommentInput,
) (DeleteTaskCommentOutput, *oauth.Target, error) {
	p, t, cm, err := h.changedTaskComment(ctx, c, in.Task, in.CommentID)
	if err != nil {
		return DeleteTaskCommentOutput{}, nil, err
	}
	if !cm.Author.Valid || cm.Author.IDV7 != c.User.ID() {
		admin, aerr := projects.IsAdmin(ctx, p, h.projectActor(c))
		if aerr != nil {
			return DeleteTaskCommentOutput{}, nil, projectError(aerr)
		}
		if !admin {
			return DeleteTaskCommentOutput{}, nil, Denied(
				"only its author, a project admin or a workspace admin can delete a comment",
			)
		}
	}
	if err = h.documents.DeleteComment(ctx, c.Workspace.ID(), cm); err != nil {
		return DeleteTaskCommentOutput{}, nil, taskCommentError(err)
	}
	return DeleteTaskCommentOutput{Deleted: true}, taskTarget(t), nil
}

// changeableTask finds a task the caller may comment on: one of a project
// they are a member of (or any, for a workspace admin), not archived.
func (h *Handler) changeableTask(ctx context.Context, c *Caller, raw string) (projects.Project, projects.Task, error) {
	p, t, err := h.visibleTask(ctx, c, raw)
	if err != nil {
		return nil, projects.Task{}, err
	}
	if err = projects.RequireMemberToChange(ctx, p, h.projectActor(c)); err != nil {
		return nil, projects.Task{}, projectError(err)
	}
	return p, t, nil
}

// commentedTask finds a task the caller may comment on, and reads the
// comment's Markdown.
func (h *Handler) commentedTask(
	ctx context.Context,
	c *Caller,
	raw, comment string,
) (projects.Task, []documents.NewBlock, error) {
	_, t, err := h.changeableTask(ctx, c, raw)
	if err != nil {
		return projects.Task{}, nil, err
	}
	body, err := h.commentBody(ctx, c, comment)
	if err != nil {
		return projects.Task{}, nil, err
	}
	return t, body, nil
}

// changedTaskComment finds a comment, not deleted, of a task the caller
// may comment on.
func (h *Handler) changedTaskComment(
	ctx context.Context,
	c *Caller,
	rawTask, rawComment string,
) (projects.Project, projects.Task, documents.Comment, error) {
	id, err := parseID("comment_id", rawComment)
	if err != nil {
		return nil, projects.Task{}, documents.Comment{}, err
	}
	p, t, err := h.changeableTask(ctx, c, rawTask)
	if err != nil {
		return nil, projects.Task{}, documents.Comment{}, err
	}
	cm, err := h.documents.TaskComment(ctx, t, id)
	if err != nil {
		return nil, projects.Task{}, documents.Comment{}, taskCommentError(err)
	}
	return p, t, cm, nil
}

// commentBody converts a comment's Markdown, which may not be empty.
func (h *Handler) commentBody(ctx context.Context, c *Caller, markdown string) ([]documents.NewBlock, error) {
	if strings.TrimSpace(markdown) == "" {
		return nil, Invalid("the comment is empty")
	}
	return h.markdownBlocks(ctx, c, markdown)
}

// taskCommentOut writes one comment of a task.
func (h *Handler) taskCommentOut(ctx context.Context, c *Caller, cm documents.Comment) (TaskComment, error) {
	w, err := h.newCommentWriter(ctx, c)
	if err != nil {
		return TaskComment{}, err
	}
	return w.comment(ctx, cm)
}

// commentWriter writes the comments of a tool call, reading the link base
// and each author once.
type commentWriter struct {
	h      *Handler
	people *people
	links  documents.LinkBase
}

// newCommentWriter starts writing comments for a call.
func (h *Handler) newCommentWriter(ctx context.Context, c *Caller) (*commentWriter, error) {
	links, err := h.documents.LinkBase(ctx, c.Workspace.ID())
	if err != nil {
		return nil, fmt.Errorf("failed to read the link base: %w", err)
	}
	return &commentWriter{h: h, people: h.newPeople(ctx, c), links: links}, nil
}

// comment writes a comment, its text in Markdown unless deleted.
func (w *commentWriter) comment(ctx context.Context, cm documents.Comment) (TaskComment, error) {
	out := TaskComment{
		ID: cm.ID.String(), Thread: cm.Thread.String(), Author: w.people.refNull(ctx, cm.Author),
		CreatedAt: cm.CreatedAt, EditedAt: cm.EditedAt, Deleted: cm.DeletedAt != nil,
		ViaApp: appName(cm.ViaApp), EditedViaApp: appName(cm.EditedViaApp),
	}
	if out.Deleted {
		return out, nil
	}
	content, err := w.h.documents.LatestContent(ctx, cm.Body)
	if err != nil {
		return TaskComment{}, fmt.Errorf("failed to read the comment's content: %w", err)
	}
	out.Text = renderMarkdown(content, w.links)
	return out, nil
}

// threadStatusChange writes the change of status a thread comments on:
// the status by its name at the time, todo for none.
func threadStatusChange(sc *documents.StatusChange) *ThreadStatusChange {
	if sc == nil {
		return nil
	}
	out := &ThreadStatusChange{Kind: string(sc.Kind), Status: "todo"}
	if sc.Name != nil {
		out.Status = *sc.Name
	}
	return out
}

// taskCommentError tells the app why a task comment call failed, or keeps
// an unexpected error to log.
func taskCommentError(err error) error {
	switch {
	case errors.Is(err, documents.ErrNoSuchThread):
		return Invalid("no such thread on this task")
	case errors.Is(err, documents.ErrNoSuchComment):
		return Invalid("no such comment on this task, or it was deleted")
	default:
		return documentError(err)
	}
}
