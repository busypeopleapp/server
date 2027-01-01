package documents

import (
	"context"
	"fmt"
	"net/http"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetThreads lists the comment threads of a page. It needs the view
// level.
func (r *Resources) HandleGetThreads(ctx context.Context, in ThreadsInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelView); err != nil {
		return route.Response{}, err
	}
	threads, err := r.documents.Threads(ctx, in.DocumentID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list threads: %w", err)
	}
	links, err := CommentMarkdownLinks(ctx, r.documents, in.WorkspaceID, in.Markdown)
	if err != nil {
		return route.Response{}, err
	}
	out := ThreadsOutput{List: make([]ThreadOutput, 0, len(threads))}
	for _, t := range threads {
		thread, errThread := r.threadOutputLinks(ctx, t, links)
		if errThread != nil {
			return route.Response{}, errThread
		}
		out.List = append(out.List, thread)
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePostThread opens a comment thread on a page. It needs the comment
// level.
func (r *Resources) HandlePostThread(ctx context.Context, in PostThreadInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelComment); err != nil {
		return route.Response{}, err
	}
	if err := r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceComments); err != nil {
		return route.Response{}, err
	}
	body, err := RichText(ctx, r.documents, in.WorkspaceID, in.Content, in.Markdown, "markdown", true)
	if err != nil {
		return route.Response{}, markdownError(ctx, err)
	}
	t, err := r.documents.CreateThread(ctx, docsModule.CreateThreadParams{
		Workspace: in.WorkspaceID, Document: in.DocumentID, Block: in.Block, Quote: in.Quote, Body: body,
		Actor: &in.Session.User,
	})
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out, err := r.threadOutput(ctx, t)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// HandlePostComment replies in a comment thread. It needs the comment
// level.
func (r *Resources) HandlePostComment(ctx context.Context, in PostCommentInput) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelComment); err != nil {
		return route.Response{}, err
	}
	if err := r.requireAllowed(ctx, in.WorkspaceID, docsModule.WorkspaceComments); err != nil {
		return route.Response{}, err
	}
	body, err := RichText(ctx, r.documents, in.WorkspaceID, in.Content, in.Markdown, "markdown", true)
	if err != nil {
		return route.Response{}, markdownError(ctx, err)
	}
	c, err := r.documents.Reply(ctx, in.WorkspaceID, in.DocumentID, in.ThreadID, body, &in.Session.User)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out, err := r.commentOutput(ctx, c)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusCreated, Response: out}, nil
}

// HandlePatchComment edits a comment; its author can, with the comment
// level.
func (r *Resources) HandlePatchComment(ctx context.Context, in PatchCommentInput) (route.Response, error) {
	c, _, err := r.loadComment(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.CommentID)
	if err != nil {
		return route.Response{}, err
	}
	if !c.Author.Valid || c.Author.IDV7 != in.Session.User {
		return route.Response{}, resterrors.NewForbidden(locale.Get(ctx).Get("only its author can edit a comment"))
	}
	body, err := RichText(ctx, r.documents, in.WorkspaceID, in.Content, in.Markdown, "markdown", true)
	if err != nil {
		return route.Response{}, markdownError(ctx, err)
	}
	if err = r.documents.EditComment(ctx, in.WorkspaceID, c, body, &in.Session.User); err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	if c, err = r.documents.Comment(ctx, in.WorkspaceID, in.DocumentID, in.CommentID); err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out, err := r.commentOutput(ctx, c)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandleDeleteComment deletes a comment; its author can, with the comment
// level, and those who manage the page.
func (r *Resources) HandleDeleteComment(ctx context.Context, in CommentInput) (http.Header, error) {
	c, level, err := r.loadComment(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.CommentID)
	if err != nil {
		return nil, err
	}
	author := c.Author.Valid && c.Author.IDV7 == in.Session.User
	// Even as a manager of the page.
	if !author && auth.IsIntegration(ctx) {
		return nil, resterrors.NewForbidden(locale.Get(ctx).Get("an integration only deletes its own comments"))
	}
	if !author && level < docsModule.LevelManage {
		return nil, resterrors.NewForbidden(
			locale.Get(ctx).Get("only its author or a page manager can delete a comment"),
		)
	}
	if err = r.documents.DeleteComment(ctx, in.WorkspaceID, c); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandlePutCommentReaction adds the caller's reaction to a comment. It
// needs the comment level.
func (r *Resources) HandlePutCommentReaction(ctx context.Context, in CommentReactionInput) (http.Header, error) {
	c, _, err := r.loadComment(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.CommentID)
	if err != nil {
		return nil, err
	}
	if err = r.documents.AddCommentReaction(ctx, in.WorkspaceID, c, in.Emoji, in.Session.User); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleDeleteCommentReaction removes the caller's reaction to a comment.
// It needs the comment level.
func (r *Resources) HandleDeleteCommentReaction(ctx context.Context, in CommentReactionInput) (http.Header, error) {
	c, _, err := r.loadComment(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, in.CommentID)
	if err != nil {
		return nil, err
	}
	if err = r.documents.RemoveCommentReaction(ctx, in.WorkspaceID, c, in.Emoji, in.Session.User); err != nil {
		return nil, documentError(ctx, err)
	}
	return nil, nil
}

// HandleResolveThread resolves a comment thread. It needs the comment
// level.
func (r *Resources) HandleResolveThread(ctx context.Context, in ThreadInput) (route.Response, error) {
	return r.resolveThread(ctx, in, true)
}

// HandleReopenThread reopens a resolved comment thread. It needs the
// comment level.
func (r *Resources) HandleReopenThread(ctx context.Context, in ThreadInput) (route.Response, error) {
	return r.resolveThread(ctx, in, false)
}

// RegisterCommentRoutes registers the comment routes.
func (r *Resources) RegisterCommentRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(s, ResourceID, http.MethodGet, "/{document_id}/threads", r.HandleGetThreads,
		route.WithResponse(http.StatusOK, &ThreadsOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "Threads, oldest first")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the comment threads of a page")),
		route.WithScope("pages:read"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/threads", r.HandlePostThread,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &ThreadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The thread")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Open a comment thread")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Opens a thread with its first comment; mark the commented text with a comment mark naming it. Needs the comment level.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/threads/{thread_id}/comments", r.HandlePostComment,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusCreated, &CommentOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The comment")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Reply in a comment thread")),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/threads/{thread_id}/resolve", r.HandleResolveThread,
		route.WithResponse(http.StatusOK, &ThreadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The thread")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Resolve a comment thread")),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPost, "/{document_id}/threads/{thread_id}/reopen", r.HandleReopenThread,
		route.WithResponse(http.StatusOK, &ThreadOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The thread")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Reopen a comment thread")),
		route.WithScope("pages:write"),
	)
	rest.AddRoute(s, ResourceID, http.MethodPatch, "/{document_id}/comments/{comment_id}", r.HandlePatchComment,
		route.WithDecodeBody(),
		route.WithResponse(http.StatusOK, &CommentOutput{}, loc.GetD(route.SPECS_DOC_DOMAIN, "The comment")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Edit a comment")),
		route.WithScope("pages:write"),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/comments/{comment_id}",
		r.HandleDeleteComment,
		route.WithResponse(http.StatusNoContent, nil, loc.GetD(route.SPECS_DOC_DOMAIN, "Comment deleted")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a comment")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Its author can, with the comment level, and those who manage the page; an integration deletes its own only.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodPut, "/{document_id}/comments/{comment_id}/reactions/{emoji}",
		r.HandlePutCommentReaction,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Reaction added, or already there")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Conflict: the comment already has 50 distinct emoji")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "InvalidRequest: emoji is not one emoji nor a live custom emoji")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "React to a comment")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Adds the caller's reaction, one Unicode emoji or :shortcode: of a custom emoji of the workspace (50 distinct ones per comment at most); reacting twice does nothing. Needs the comment level.",
		)),
		route.WithScope("pages:write"),
	)
	rest.AddNoOutputRoute(s, ResourceID, http.MethodDelete, "/{document_id}/comments/{comment_id}/reactions/{emoji}",
		r.HandleDeleteCommentReaction,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Reaction removed, or not there")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Remove a reaction to a comment")),
		route.WithScope("pages:write"),
	)
}

// resolveThread resolves or reopens a thread.
func (r *Resources) resolveThread(ctx context.Context, in ThreadInput, resolved bool) (route.Response, error) {
	if _, _, err := r.loadPage(ctx, in.AuthenticatedWorkspaceUser, in.DocumentID, docsModule.LevelComment); err != nil {
		return route.Response{}, err
	}
	t, err := r.documents.ResolveThread(ctx, in.WorkspaceID, in.DocumentID, in.ThreadID, resolved, &in.Session.User)
	if err != nil {
		return route.Response{}, documentError(ctx, err)
	}
	out, err := r.threadOutput(ctx, t)
	if err != nil {
		return route.Response{}, err
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// loadComment loads a comment of a page the caller comments on; returns
// their level.
func (r *Resources) loadComment(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	document, id types.IDV7,
) (docsModule.Comment, docsModule.Level, error) {
	_, level, err := r.loadPage(ctx, in, document, docsModule.LevelComment)
	if err != nil {
		return docsModule.Comment{}, 0, err
	}
	c, err := r.documents.Comment(ctx, in.WorkspaceID, document, id)
	if err != nil {
		return docsModule.Comment{}, 0, documentError(ctx, err)
	}
	return c, level, nil
}

// threadOutput returns a thread with its comments' bodies.
func (r *Resources) threadOutput(ctx context.Context, t docsModule.Thread) (ThreadOutput, error) {
	return r.threadOutputLinks(ctx, t, nil)
}

// threadOutputLinks returns a thread with its comments' bodies, and with
// links, in Markdown too.
func (r *Resources) threadOutputLinks(
	ctx context.Context,
	t docsModule.Thread,
	links *docsModule.LinkBase,
) (ThreadOutput, error) {
	out := ThreadOutput{
		ID: t.ID, Anchor: string(t.Anchor), Block: t.Block, BlockIDs: t.BlockIDs, Quote: t.Quote,
		CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt,
		ResolvedAt: t.ResolvedAt, ResolvedBy: t.ResolvedBy, Orphaned: t.Orphaned,
		Comments: make([]CommentOutput, 0, len(t.Comments)),
	}
	for _, c := range t.Comments {
		comment, err := CommentOutputOf(ctx, r.documents, r.apps, c, links)
		if err != nil {
			return ThreadOutput{}, err
		}
		out.Comments = append(out.Comments, comment)
	}
	return out, nil
}

// commentOutput returns a comment with its body, unless deleted.
func (r *Resources) commentOutput(ctx context.Context, c docsModule.Comment) (CommentOutput, error) {
	return CommentOutputOf(ctx, r.documents, r.apps, c, nil)
}

// commentError maps the comment errors.
func commentError(ctx context.Context, err error) error {
	if restErr := CommentError(ctx, err); restErr != nil {
		return restErr
	}
	return nil
}
