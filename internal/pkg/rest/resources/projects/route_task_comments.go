package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	module "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	docsResource "busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetTaskThreads lists the comment threads of a task: anyone who
// sees the project reads them.
func (r *Resources) HandleGetTaskThreads(ctx context.Context, in TaskThreadsInput) (route.Response, error) {
	_, t, restErr := r.commentedTask(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, false)
	if restErr != nil {
		return route.Response{}, restErr
	}
	threads, err := r.documents.TaskThreads(ctx, t.ID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list task threads: %w", err)
	}
	links, err := docsResource.CommentMarkdownLinks(ctx, r.documents, in.WorkspaceID, in.Markdown)
	if err != nil {
		return route.Response{}, err
	}
	out := TaskThreadsOutput{List: make([]TaskThreadOutput, 0, len(threads))}
	for _, th := range threads {
		thread, errThread := r.taskThreadOutput(ctx, th, links)
		if errThread != nil {
			return route.Response{}, errThread
		}
		out.List = append(out.List, thread)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostTaskThread opens a comment thread on a task, optionally on a
// status change of the caller's. Project members and workspace admins
// comment, in a project not archived.
func (r *Resources) HandlePostTaskThread(ctx context.Context, in PostTaskThreadInput) (route.Response, error) {
	_, t, restErr := r.commentedTask(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, true)
	if restErr != nil {
		return route.Response{}, restErr
	}
	body, err := docsResource.RichText(ctx, r.documents, in.WorkspaceID, in.Content, in.Markdown, "markdown", true)
	if err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	th, err := r.documents.CreateTaskThread(ctx, docsModule.CreateTaskThreadParams{
		Workspace: in.WorkspaceID, Task: t, Activity: in.Activity, Body: body, Actor: in.Session.User,
	})
	if err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	out, err := r.taskThreadOutput(ctx, th, nil)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// HandlePostTaskComment replies in a comment thread of a task.
func (r *Resources) HandlePostTaskComment(ctx context.Context, in PostTaskCommentInput) (route.Response, error) {
	_, t, restErr := r.commentedTask(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, true)
	if restErr != nil {
		return route.Response{}, restErr
	}
	body, err := docsResource.RichText(ctx, r.documents, in.WorkspaceID, in.Content, in.Markdown, "markdown", true)
	if err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	c, err := r.documents.ReplyTask(ctx, in.WorkspaceID, t, in.ThreadID, body, in.Session.User)
	if err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	out, err := docsResource.CommentOutputOf(ctx, r.documents, r.apps, c, nil)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// HandlePatchTaskComment edits a comment of a task; only its author can.
func (r *Resources) HandlePatchTaskComment(ctx context.Context, in PatchTaskCommentInput) (route.Response, error) {
	_, t, c, restErr := r.loadTaskComment(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, in.CommentID)
	if restErr != nil {
		return route.Response{}, restErr
	}
	if !c.Author.Valid || c.Author.IDV7 != in.Session.User {
		return route.Response{}, resterrors.NewForbidden(locale.Get(ctx).Get("only its author can edit a comment"))
	}
	body, err := docsResource.RichText(ctx, r.documents, in.WorkspaceID, in.Content, in.Markdown, "markdown", true)
	if err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	if err = r.documents.EditComment(ctx, in.WorkspaceID, c, body, &in.Session.User); err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	if c, err = r.documents.TaskComment(ctx, t, in.CommentID); err != nil {
		return route.Response{}, taskCommentError(ctx, err)
	}
	out, err := docsResource.CommentOutputOf(ctx, r.documents, r.apps, c, nil)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleDeleteTaskComment deletes a comment of a task: its author, a
// project admin or a workspace admin can.
func (r *Resources) HandleDeleteTaskComment(ctx context.Context, in TaskCommentInput) (http.Header, error) {
	p, _, c, restErr := r.loadTaskComment(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, in.CommentID)
	if restErr != nil {
		return nil, restErr
	}
	if !c.Author.Valid || c.Author.IDV7 != in.Session.User {
		// Even as a project admin.
		if auth.IsIntegration(ctx) {
			return nil, resterrors.NewForbidden(locale.Get(ctx).Get("an integration only deletes its own comments"))
		}
		admin, errAdmin := r.isProjectOrWorkspaceAdmin(ctx, in.Workspace, p, in.Session.User)
		if errAdmin != nil {
			return nil, errAdmin
		}
		if !admin {
			return nil, resterrors.NewForbidden(locale.Get(ctx).Get(
				"only its author, a project admin or a workspace admin can delete a comment",
			))
		}
	}
	if err := r.documents.DeleteComment(ctx, in.WorkspaceID, c); err != nil {
		return nil, taskCommentError(ctx, err)
	}
	return nil, nil
}

// HandlePutTaskCommentReaction adds the caller's reaction to a comment of a
// task.
func (r *Resources) HandlePutTaskCommentReaction(
	ctx context.Context,
	in TaskCommentReactionInput,
) (http.Header, error) {
	_, _, c, restErr := r.loadTaskComment(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, in.CommentID)
	if restErr != nil {
		return nil, restErr
	}
	if err := r.documents.AddCommentReaction(ctx, in.WorkspaceID, c, in.Emoji, in.Session.User); err != nil {
		return nil, taskCommentError(ctx, err)
	}
	return nil, nil
}

// HandleDeleteTaskCommentReaction removes the caller's reaction to a
// comment of a task.
func (r *Resources) HandleDeleteTaskCommentReaction(
	ctx context.Context,
	in TaskCommentReactionInput,
) (http.Header, error) {
	_, _, c, restErr := r.loadTaskComment(ctx, in.AuthenticatedWorkspaceUser, in.ID, in.TaskID, in.CommentID)
	if restErr != nil {
		return nil, restErr
	}
	if err := r.documents.RemoveCommentReaction(ctx, in.WorkspaceID, c, in.Emoji, in.Session.User); err != nil {
		return nil, taskCommentError(ctx, err)
	}
	return nil, nil
}

// RegisterTaskCommentRoutes registers the comment routes of tasks.
func (r *Resources) RegisterTaskCommentRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodGet,
		"/{id}/tasks/{task_id}/threads",
		r.HandleGetTaskThreads,
		route.WithResponse(
			http.StatusOK,
			&TaskThreadsOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Threads, oldest first"),
		),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the comment threads of a task")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"A sub-task's threads are its own. Deleted replies are left out; a deleted first comment stays as a placeholder while replies remain.",
		)),
		route.WithScope("tasks:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/tasks/{task_id}/threads", r.HandlePostTaskThread,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &TaskThreadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The thread")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "ProjectArchived: the project is archived")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open a comment thread on a task")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Opens a thread with its first comment, optionally on a status change: the activity of the caller's own status change, completion, reopening, archiving or unarchiving of this task, without a thread yet (422 otherwise). Project members and workspace admins comment.",
		)),
		route.WithScope("tasks:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{id}/tasks/{task_id}/threads/{thread_id}/comments",
		r.HandlePostTaskComment,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &docsResource.CommentOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The comment")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "ProjectArchived: the project is archived")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Reply in a comment thread of a task")),
		route.WithScope("tasks:write"),
	)
	rest.AddRoute(
		s,
		ResourceID,
		http.MethodPatch,
		"/{id}/tasks/{task_id}/comments/{comment_id}",
		r.HandlePatchTaskComment,
		route.WithDecodeBody(),
		route.WithResponse(
			http.StatusOK,
			&docsResource.CommentOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The comment"),
		),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "ProjectArchived: the project is archived")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Edit a comment of a task")),
		route.WithDescription(loc.GetD(route.SPECS_DOC_DOMAIN,
			"Replaces the comment's body; only its author can.")),
		route.WithScope("tasks:write"),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{id}/tasks/{task_id}/comments/{comment_id}",
		r.HandleDeleteTaskComment,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Comment deleted")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "ProjectArchived: the project is archived")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a comment of a task")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Its author, a project admin or a workspace admin can; an integration deletes its own only. A thread whose comments are all deleted disappears.",
		)),
		route.WithScope("tasks:write"),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut,
		"/{id}/tasks/{task_id}/comments/{comment_id}/reactions/{emoji}", r.HandlePutTaskCommentReaction,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Reaction added, or already there")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{}, loc.GetD(route.SPECS_DOC_DOMAIN,
			"ProjectArchived: the project is archived; Conflict: the comment already has 50 distinct emoji")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "InvalidRequest: emoji is not one emoji nor a live custom emoji")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "React to a comment of a task")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds the caller's reaction, one Unicode emoji or :shortcode: of a custom emoji of the workspace (50 distinct ones per comment at most); reacting twice does nothing.",
		)),
		route.WithScope("tasks:write"),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete,
		"/{id}/tasks/{task_id}/comments/{comment_id}/reactions/{emoji}", r.HandleDeleteTaskCommentReaction,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Reaction removed, or not there")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "ProjectArchived: the project is archived")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a reaction to a comment of a task")),
		route.WithScope("tasks:write"),
	)
}

// commentedTask loads a task of a project of the workspace for its
// comments: to read them, the caller sees the project; to write, the
// caller is a project member or a workspace admin, and the project is not
// archived.
func (r *Resources) commentedTask(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	projectID, taskID types.IDV7,
	write bool,
) (module.Project, module.Task, *resterrors.Error) {
	p, restErr := r.loadProjectInWorkspace(ctx, projectID, in.WorkspaceID)
	if restErr != nil {
		return nil, module.Task{}, restErr
	}
	user := in.Session.User
	if restErr = r.requireProjectVisible(ctx, in.Workspace, p, &user); restErr != nil {
		return nil, module.Task{}, restErr
	}
	if write {
		if restErr = r.requireProjectMembershipOrWorkspaceAdmin(ctx, in.Workspace, p, user); restErr != nil {
			return nil, module.Task{}, restErr
		}
	}
	t, restErr := r.loadTaskInProject(ctx, taskID, projectID, in.WorkspaceID)
	if restErr != nil {
		return nil, module.Task{}, restErr
	}
	return p, t, nil
}

// loadTaskComment loads a comment of a task the caller may comment on.
func (r *Resources) loadTaskComment(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	projectID, taskID, commentID types.IDV7,
) (module.Project, module.Task, docsModule.Comment, *resterrors.Error) {
	p, t, restErr := r.commentedTask(ctx, in, projectID, taskID, true)
	if restErr != nil {
		return nil, module.Task{}, docsModule.Comment{}, restErr
	}
	c, err := r.documents.TaskComment(ctx, t, commentID)
	if err != nil {
		if restErr = docsResource.CommentError(ctx, err); restErr != nil {
			return nil, module.Task{}, docsModule.Comment{}, restErr
		}
		r.logger.Warn("failed to read a task comment")
		return nil, module.Task{}, docsModule.Comment{}, resterrors.NewServer()
	}
	return p, t, c, nil
}

// taskThreadOutput returns a thread of a task with its comments' bodies,
// and with links, in Markdown too.
func (r *Resources) taskThreadOutput(
	ctx context.Context,
	th docsModule.Thread,
	links *docsModule.LinkBase,
) (TaskThreadOutput, error) {
	out := TaskThreadOutput{
		ID: th.ID, Task: th.Task.IDV7, CreatedBy: th.CreatedBy, CreatedAt: th.CreatedAt,
		StatusChange: statusChangeOutput(th.StatusChange),
		Comments:     make([]docsResource.CommentOutput, 0, len(th.Comments)),
	}
	for _, c := range th.Comments {
		comment, err := docsResource.CommentOutputOf(ctx, r.documents, r.apps, c, links)
		if err != nil {
			return TaskThreadOutput{}, err
		}
		out.Comments = append(out.Comments, comment)
	}
	return out, nil
}

// taskCommentError maps the errors of task comments to REST errors; any
// other error is wrapped as is.
func taskCommentError(ctx context.Context, err error) error {
	if restErr := docsResource.MarkdownError(ctx, err, "markdown"); restErr != nil {
		return restErr
	}
	if restErr := docsResource.CommentError(ctx, err); restErr != nil {
		return restErr
	}
	if restErr := docsResource.ContentError(ctx, err); restErr != nil {
		return restErr
	}
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrInvalidThreadActivity):
		e := resterrors.NewInvalidRequest()
		e.FieldError("activity", loc.Get(
			"must be your own status change, completion or archiving of this task, without a thread yet",
		))
		return e
	case errors.Is(err, docsModule.ErrInvalidBlock):
		return resterrors.NewInvalidRequest(loc.Get("invalid document block"))
	case errors.Is(err, module.ErrProjectArchived):
		return resterrors.NewProjectArchived(loc.Get("unarchive the project to change it"))
	}
	return fmt.Errorf("failed to change a task comment: %w", err)
}
