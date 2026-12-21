package documents

import (
	"context"
	"errors"
	"fmt"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// CommentOutputOf returns a comment of a page or of a task with its body,
// its apps and its reactions, unless deleted; with links (see
// [docsModule.Instance.MarkdownLinks]), its body in Markdown too. The
// projects resource uses it for task comments.
func CommentOutputOf(
	ctx context.Context,
	contents CommentContents,
	apps Apps,
	c docsModule.Comment,
	links *docsModule.LinkBase,
) (CommentOutput, error) {
	out := CommentOutput{
		ID: c.ID, Body: c.Body, Author: c.Author, CreatedAt: c.CreatedAt, EditedAt: c.EditedAt, DeletedAt: c.DeletedAt,
		Reactions: make([]ReactionOutput, 0, len(c.Reactions)),
	}
	if c.DeletedAt != nil {
		return out, nil
	}
	for _, reaction := range c.Reactions {
		out.Reactions = append(out.Reactions, ReactionOutput{Emoji: reaction.Emoji, Users: reaction.Users})
	}
	marks := apps.Outputs(ctx, c.ViaApp, c.EditedViaApp)
	out.ViaApp, out.EditedViaApp = marks[0], marks[1]
	content, err := contents.LatestContent(ctx, c.Body)
	if err != nil {
		return CommentOutput{}, fmt.Errorf("failed to read a comment: %w", err)
	}
	out.Content = content
	if links != nil {
		out.Markdown = new(docsModule.ProseMirrorMarkdown(content, *links))
	}
	return out, nil
}

// CommentMarkdownLinks returns, when markdown is asked, the link base
// [CommentOutputOf] writes comments in Markdown under: the one their
// Markdown is written back under; nil otherwise. The projects resource
// uses it for task comments.
func CommentMarkdownLinks(
	ctx context.Context,
	links MarkdownLinks,
	workspace types.IDV7,
	markdown bool,
) (*docsModule.LinkBase, error) {
	if !markdown {
		return nil, nil
	}
	base, err := links.MarkdownLinks(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to read the link base: %w", err)
	}
	return &base, nil
}

// CommentError is the REST error of a comment error of the documents
// package (a thread or a comment that does not exist, an invalid
// reaction); nil for any other error. The projects resource uses it for
// task comments.
func CommentError(ctx context.Context, err error) *resterrors.Error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, docsModule.ErrNoSuchThread):
		return resterrors.NewNotFound(loc.Get("thread does not exist"))
	case errors.Is(err, docsModule.ErrNoSuchComment):
		return resterrors.NewNotFound(loc.Get("comment does not exist"))
	case errors.Is(err, docsModule.ErrInvalidEmoji):
		e := resterrors.NewInvalidRequest()
		e.FieldError("emoji", loc.Get("must be one emoji, or :shortcode: of a custom emoji of the workspace"))
		return e
	case errors.Is(err, docsModule.ErrTooManyReactions):
		return resterrors.NewConflict(loc.Get("this comment already has 50 different reactions"))
	}
	return nil
}
