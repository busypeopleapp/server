package workspaces

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
)

//go:generate bptool inputs -in $GOFILE

// HandleGetEmoji lists the custom emoji of the session workspace, by
// shortcode.
func (r *Resources) HandleGetEmoji(ctx context.Context, in GetEmojiInput) (route.Response, error) {
	list, err := r.emoji.List(ctx, in.WorkspaceID)
	if err != nil {
		return route.Response{}, fmt.Errorf("failed to list the emoji: %w", err)
	}
	out := &EmojiListOutput{List: make([]*EmojiOutput, 0, len(list))}
	for _, e := range list {
		out.List = append(out.List, NewEmojiOutput(e))
	}
	return route.Response{StatusCode: http.StatusOK, Response: out}, nil
}

// HandlePutEmoji adds a custom emoji to the session workspace, from the
// image in the body.
//
// The route is registered without WithDecodeBody: the raw image reaches
// the handler untouched.
func (r *Resources) HandlePutEmoji(ctx context.Context, in PutEmojiInput) (route.Response, error) {
	loc := locale.Get(ctx)
	req := route.GetRequest(ctx)
	if req == nil || req.Body == nil {
		return route.Response{}, resterrors.NewInvalidRequest(loc.Get("missing request body"))
	}
	e, err := r.emoji.Add(ctx, in.WorkspaceID, in.User.ID(), in.Shortcode, req.Body)
	if err != nil {
		return route.Response{}, emojiError(ctx, err)
	}
	return route.Response{StatusCode: http.StatusCreated, Response: NewEmojiOutput(e)}, nil
}

// HandleDeleteEmoji deletes a custom emoji of the session workspace.
func (r *Resources) HandleDeleteEmoji(ctx context.Context, in DeleteEmojiInput) (http.Header, error) {
	if err := r.emoji.Delete(ctx, in.WorkspaceID, in.User.ID(), in.Shortcode); err != nil {
		return nil, emojiError(ctx, err)
	}
	return nil, nil
}

// RegisterEmojiRoutes registers GET /emoji, then PUT and DELETE
// /emoji/{shortcode}.
func (r *Resources) RegisterEmojiRoutes(s *rest.Server) {
	loc := i18n.DefaultLocale
	rest.AddRoute(
		s, ResourceID, http.MethodGet, "/emoji",
		r.HandleGetEmoji,
		route.WithResponse(http.StatusOK, &EmojiListOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The custom emoji of the workspace, by shortcode")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "List the custom emoji")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"The custom emoji of the session workspace, deleted ones left out. Members write them :shortcode:. The workspace.emoji realtime frame tells when one is added or deleted.",
		)),
	)
	rest.AddRoute(
		s, ResourceID, http.MethodPut, "/emoji/{shortcode}",
		r.HandlePutEmoji,
		route.WithRouteTimeout(pictureUploadTimeout),
		route.WithReadTimeout(pictureUploadTimeout),
		route.WithResponse(http.StatusCreated, &EmojiOutput{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The emoji added")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Only admins add emoji in this workspace")),
		route.WithResponse(http.StatusConflict, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "The shortcode is used, or was used by a deleted emoji")),
		route.WithResponse(http.StatusUnprocessableEntity, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Invalid shortcode or image")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Add a custom emoji")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Workspace admins, or members when the workspace.custom_emoji_members setting is on: add an emoji under a shortcode. The body is the image itself (any Content-Type): a square JPEG, PNG, WebP or non-animated GIF (sides may differ by 1 pixel), 32 to 512 pixels, up to 256 KB. It is re-encoded (metadata dropped) at 128 pixels at most. An emoji is never renamed nor changed, only deleted, and a deleted emoji's shortcode is never used again.",
		)),
	)
	rest.AddNoOutputRoute(
		s, ResourceID, http.MethodDelete, "/emoji/{shortcode}",
		r.HandleDeleteEmoji,
		route.WithResponse(http.StatusNoContent, nil,
			loc.GetD(route.SPECS_DOC_DOMAIN, "Emoji deleted")),
		route.WithResponse(http.StatusForbidden, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "Not allowed to delete this emoji")),
		route.WithResponse(http.StatusNotFound, &resterrors.Error{},
			loc.GetD(route.SPECS_DOC_DOMAIN, "No such emoji")),
		route.WithSummary(loc.GetD(route.SPECS_DOC_DOMAIN, "Delete a custom emoji")),
		route.WithDescription(loc.GetD(
			route.SPECS_DOC_DOMAIN,
			"Workspace admins delete any emoji, notifying the member who added it; members delete their own while the workspace.custom_emoji_members setting is on. The reactions with it, on chat messages and comments, are removed, its image is deleted, and its shortcode is never used again.",
		)),
	)
}

// emojiError translates the errors of an emoji change.
func emojiError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	var picErr *files.PictureError
	switch {
	case errors.As(err, &picErr):
		e := resterrors.NewInvalidRequest()
		e.FieldError("emoji", emojiProblem(loc, picErr.Problem))
		return e
	case errors.Is(err, customemoji.ErrInvalidShortcode):
		e := resterrors.NewInvalidRequest()
		e.FieldError("shortcode", loc.Get("a shortcode is 2 to 32 lowercase letters, digits, _ or -"))
		return e
	case errors.Is(err, customemoji.ErrStandardShortcode):
		e := resterrors.NewInvalidRequest()
		e.FieldError("shortcode", loc.Get("this shortcode is a standard emoji"))
		return e
	case errors.Is(err, customemoji.ErrShortcodeTaken):
		return resterrors.NewConflict(loc.Get("this shortcode is used, or was used by a deleted emoji"))
	case errors.Is(err, customemoji.ErrNotAllowed):
		return resterrors.NewForbidden(loc.Get("you cannot manage this emoji"))
	case errors.Is(err, customemoji.ErrNoSuchEmoji):
		return resterrors.NewNotFound(loc.Get("no such emoji"))
	case errors.Is(err, files.ErrQuota):
		return resterrors.NewPlanQuota(loc.Get("workspace storage quota is reached"))
	case errors.Is(err, files.ErrNoStorage):
		return resterrors.NewNoStorage(loc.Get("no storage is available to hold this file"))
	default:
		return fmt.Errorf("failed to change the emoji: %w", err)
	}
}

// emojiProblem says why an emoji image is refused.
func emojiProblem(loc i18n.Locale, p files.PictureProblem) string {
	switch p {
	case files.PictureAnimated:
		return loc.Get("an emoji cannot be animated")
	case files.PictureNotSquare:
		return loc.Get("an emoji is square")
	case files.PictureTooSmall:
		return loc.Get("an emoji is at least 32 pixels wide")
	case files.PictureTooLarge:
		return loc.Get("an emoji is at most 512 pixels wide")
	case files.PictureTooHeavy:
		return loc.Get("an emoji is at most 256 KB")
	case files.PictureFormat:
		return loc.Get("an emoji is a JPEG, PNG, WebP or GIF image")
	}
	return loc.Get("invalid emoji image")
}
