package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// CommentBody is what a comment shows: a text, images or both.
type CommentBody struct {
	// Text is plain text with <@user id> mentions ([CommentDoc]).
	Text string
	// Images are shown under the text, in their order.
	Images []CommentImage
}

// CommentImage is an image of a comment.
type CommentImage struct {
	// File is the id of a PNG, JPEG, GIF or WebP file of the workspace
	// ([Client.UploadFile], without a chat).
	File string
	// Alt says what the image shows, for who cannot see it.
	Alt string
}

// CreateTaskComment comments on a task (tasks:write, and files:read for
// images, which files:write includes): a reply in a thread, or a new thread
// when thread is empty. The error matches [ErrInvalidFile] for an image that
// cannot be shown.
func (c *Client) CreateTaskComment(
	ctx context.Context,
	project, task, thread string,
	body CommentBody,
) (*Comment, error) {
	return c.createComment(ctx, taskPath(project, task), thread, body)
}

// EditTaskComment replaces a comment of the bot on a task, text and images:
// an image left out is no longer shown, and its file stays
// ([Client.DeleteFile]). It needs the scopes of [Client.CreateTaskComment];
// files:read only for images the comment does not have yet. Another's comment
// is refused (403).
func (c *Client) EditTaskComment(
	ctx context.Context,
	project, task, comment string,
	body CommentBody,
) (*Comment, error) {
	return c.editComment(ctx, taskPath(project, task), comment, body)
}

// DeleteTaskComment deletes a comment of the bot on a task (tasks:write). The
// files of its images stay ([Client.DeleteFile]). Another's comment is refused
// (403), even when the bot is an admin of the project.
func (c *Client) DeleteTaskComment(ctx context.Context, project, task, comment string) error {
	return c.deleteComment(ctx, taskPath(project, task), comment)
}

// CreatePageComment comments on a page (pages:write, and files:read for
// images): a reply in a thread, or a new thread on the whole page when thread
// is empty. It works as [Client.CreateTaskComment].
func (c *Client) CreatePageComment(ctx context.Context, page, thread string, body CommentBody) (*Comment, error) {
	return c.createComment(ctx, pagePath(page), thread, body)
}

// EditPageComment replaces a comment of the bot on a page, as
// [Client.EditTaskComment] does on a task (pages:write).
func (c *Client) EditPageComment(ctx context.Context, page, comment string, body CommentBody) (*Comment, error) {
	return c.editComment(ctx, pagePath(page), comment, body)
}

// DeletePageComment deletes a comment of the bot on a page, as
// [Client.DeleteTaskComment] does on a task (pages:write).
func (c *Client) DeletePageComment(ctx context.Context, page, comment string) error {
	return c.deleteComment(ctx, pagePath(page), comment)
}

// commentInput is a comment as the routes take it.
type commentInput struct {
	Content json.RawMessage `json:"content"`
}

// createComment comments on what is at base: a new thread, or a reply.
func (c *Client) createComment(ctx context.Context, base, thread string, body CommentBody) (*Comment, error) {
	in := commentInput{Content: commentDoc(body)}
	if thread != "" {
		out := &Comment{}
		if err := c.Do(ctx, http.MethodPost, base+"/threads/"+url.PathEscape(thread)+"/comments", in, out); err != nil {
			return nil, err
		}
		return out, nil
	}
	out := &Thread{}
	if err := c.Do(ctx, http.MethodPost, base+"/threads", in, out); err != nil {
		return nil, err
	}
	if len(out.Comments) == 0 {
		return &Comment{}, nil
	}
	return &out.Comments[0], nil
}

// editComment replaces a comment of what is at base.
func (c *Client) editComment(ctx context.Context, base, comment string, body CommentBody) (*Comment, error) {
	out := &Comment{}
	path := base + "/comments/" + url.PathEscape(comment)
	if err := c.Do(ctx, http.MethodPatch, path, commentInput{Content: commentDoc(body)}, out); err != nil {
		return nil, err
	}
	return out, nil
}

// deleteComment deletes a comment of what is at base.
func (c *Client) deleteComment(ctx context.Context, base, comment string) error {
	return c.Do(ctx, http.MethodDelete, base+"/comments/"+url.PathEscape(comment), nil, nil)
}
