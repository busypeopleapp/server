package files

import (
	"context"
	"errors"
	"fmt"

	"busypeople.tech/server/internal/pkg/chats"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// access is what a request does with a file.
type access int

const (
	// accessRead reads a file, its metadata or its renditions.
	accessRead access = iota
	// accessWrite uploads a file's content or deletes it.
	accessWrite
)

// getFile loads a file the caller may use, in the workspace the request
// was made against.
//
// Refusals are reported as "not found" rather than "forbidden": file
// identifiers are shared between workspaces in one table, and answering
// "that exists but is not yours" would let any member of any workspace
// probe for identifiers belonging to others. Writing follows
// [filesPkg.RequireWriter]; reading a chat file or a call background
// follows the chats' rules (see [Resources.checkChatFile] and
// [Resources.checkBackgroundFile]).
func (r *Resources) getFile(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	id types.IDV7,
	mode access,
) (*filesPkg.File, error) {
	f, err := r.files.Get(ctx, id)
	if err != nil {
		return nil, mapFileError(ctx, err, "failed to get file")
	}
	if err = filesPkg.RequireInWorkspace(f, in.WorkspaceID); err != nil {
		return nil, mapFileError(ctx, err, "failed to get file")
	}
	if err = checkIntegrationFile(ctx, in, f, mode); err != nil {
		return nil, err
	}
	// A profile picture or a custom emoji is read by the workspace's
	// members, and changed through the member picture or emoji routes only.
	if (f.ProfilePicture() || f.Emoji()) && mode == accessWrite {
		return nil, resterrors.NewNotFound(locale.Get(ctx).Get("no such file"))
	}
	if mode == accessWrite {
		if err = filesPkg.RequireWriter(f, in.User.ID()); err != nil {
			return nil, mapFileError(ctx, err, "failed to check file access")
		}
		return f, nil
	}
	if f.Chat().Valid {
		if err = r.checkChatFile(ctx, in, f); err != nil {
			return nil, err
		}
	}
	if f.Background() {
		if err = r.checkBackgroundFile(ctx, in, f); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// checkIntegrationFile applies the scopes of an integration's token to a
// file, which follows the area it belongs to: a chat's file is read with
// chats:read and written with chats:write too, a profile picture or a
// custom emoji is read with any token, a call background is out of reach, and any other file
// (the workspace's library) is read with files:read. The routes writing a
// file need files:write, and an integration writes only the files it
// uploaded. Nil for a person.
func checkIntegrationFile(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	f *filesPkg.File,
	mode access,
) error {
	if !auth.IsIntegration(ctx) {
		return nil
	}
	switch {
	case f.Background():
		return auth.RefuseIntegration(ctx)
	case mode == accessWrite:
		if up := f.Uploader(); !up.Valid || up.IDV7 != in.User.ID() {
			return resterrors.NewNotFound(locale.Get(ctx).Get("no such file"))
		}
		if f.Chat().Valid {
			return auth.RequireScope(ctx, "chats:write")
		}
		return nil
	case f.ProfilePicture(), f.Emoji():
		return nil
	case f.Chat().Valid:
		return auth.RequireScope(ctx, "chats:read")
	default:
		return auth.RequireScope(ctx, "files:read")
	}
}

// checkBackgroundFile applies the reading rules of a call background
// image: its uploader's, and the workspace's once it is a shared
// background.
func (r *Resources) checkBackgroundFile(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	f *filesPkg.File,
) error {
	user := in.User.ID()
	var uploader *types.IDV7
	if up := f.Uploader(); up.Valid {
		uploader = &up.IDV7
	}
	err := r.chats.CheckBackgroundFileAccess(ctx, f.Workspace(), f.ID(), uploader, chats.Actor{User: user})
	if errors.Is(err, chats.ErrDisabled) {
		return resterrors.NewForbidden(locale.Get(ctx).Get("chats are disabled in this workspace"))
	}
	if errors.Is(err, chats.ErrNoSuchFile) {
		return resterrors.NewNotFound(locale.Get(ctx).Get("no such file"))
	}
	if err != nil {
		return fmt.Errorf("failed to check background file access: %w", err)
	}
	return nil
}

// checkBackgroundUpload checks a call background image may be registered.
func (r *Resources) checkBackgroundUpload(ctx context.Context, in PostInput) error {
	loc := locale.Get(ctx)
	if in.Chat != nil {
		e := resterrors.NewInvalidRequest()
		e.FieldError("background", loc.Get("a file is for a chat or a call background, not both"))
		return e
	}
	err := r.chats.CheckBackgroundUpload(ctx, in.WorkspaceID, in.MimeType, in.Size)
	switch {
	case errors.Is(err, chats.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("chats are disabled in this workspace"))
	case errors.Is(err, chats.ErrBackgroundsDisabled):
		return resterrors.NewForbidden(loc.Get("this workspace does not allow custom backgrounds"))
	case errors.Is(err, chats.ErrInvalidBackground):
		e := resterrors.NewInvalidRequest()
		e.FieldError("mime_type", loc.Get("a call background is a JPEG, PNG or WebP image of up to 10 MB"))
		return e
	case err != nil:
		return fmt.Errorf("failed to check background upload: %w", err)
	}
	return nil
}

// checkChatFile applies the reading rules of a chat file, which follow the
// chat: its uploader before it is sent, the chat's members after, workspace
// admins once its message is deleted.
func (r *Resources) checkChatFile(
	ctx context.Context,
	in workspace.AuthenticatedWorkspaceUser,
	f *filesPkg.File,
) error {
	loc := locale.Get(ctx)
	user := in.User.ID()
	isAdmin, err := in.Workspace.IsAdmin(ctx, user)
	if err != nil {
		return fmt.Errorf("failed to check workspace admin: %w", err)
	}
	cf := chats.ChatFile{Workspace: f.Workspace(), Chat: f.Chat().IDV7, Removed: f.Removed()}
	if msg := f.ChatMessage(); msg.Valid {
		cf.Message = &msg.IDV7
	}
	if up := f.Uploader(); up.Valid {
		cf.Uploader = &up.IDV7
	}
	err = r.chats.CheckFileAccess(
		ctx,
		cf,
		chats.Actor{User: user, WorkspaceAdmin: isAdmin, Bot: auth.IsIntegration(ctx)},
	)
	if errors.Is(err, chats.ErrDisabled) {
		return resterrors.NewForbidden(loc.Get("chats are disabled in this workspace"))
	}
	if errors.Is(err, chats.ErrNoSuchFile) {
		return resterrors.NewNotFound(loc.Get("no such file"))
	}
	if err != nil {
		return fmt.Errorf("failed to check chat file access: %w", err)
	}
	return nil
}

// mapChatError translates the chats errors of a chat file registration.
func mapChatError(ctx context.Context, err error) error {
	loc := locale.Get(ctx)
	switch {
	case errors.Is(err, chats.ErrNoSuchChat), errors.Is(err, chats.ErrNotMember):
		e := resterrors.NewInvalidRequest()
		e.FieldError("chat", loc.Get("not a member of this chat"))
		return e
	case errors.Is(err, chats.ErrBotOnlySends):
		return resterrors.NewConflict(loc.Get("this bot only sends messages: you cannot write to it"))
	case errors.Is(err, chats.ErrReadOnly):
		return resterrors.NewConflict(loc.Get("chat is read-only"))
	case errors.Is(err, chats.ErrEncryptedOnly):
		e := resterrors.NewInvalidRequest()
		e.FieldError(
			"mime_type",
			loc.Get("files of a private chat are encrypted: declare them as application/octet-stream"),
		)
		return e
	case errors.Is(err, chats.ErrPrivateUnavailable):
		return resterrors.NewForbidden(loc.Get("this workspace does not allow private chats"))
	case errors.Is(err, chats.ErrDisabled):
		return resterrors.NewForbidden(loc.Get("chats are disabled in this workspace"))
	default:
		return fmt.Errorf("failed to check the chat: %w", err)
	}
}

// mapFileError translates a domain error into its REST equivalent,
// wrapping anything unrecognised so the server layer logs it and answers
// 500.
func mapFileError(ctx context.Context, err error, wrap string) error {
	loc := locale.Get(ctx)

	switch {
	case errors.Is(err, filesPkg.ErrNoSuchFile):
		return resterrors.NewNotFound(loc.Get("no such file"))
	case errors.Is(err, filesPkg.ErrInvalidUploadToken):
		return resterrors.NewNotFound(loc.Get("this upload link is invalid or expired"))
	case errors.Is(err, filesPkg.ErrNoSuchVariant):
		return resterrors.NewNotFound(loc.Get("no such file rendition"))
	case errors.Is(err, filesPkg.ErrNameInvalid):
		return resterrors.NewInvalidRequest(loc.Get("file name is invalid"))
	case errors.Is(err, filesPkg.ErrQuota):
		return resterrors.NewPlanQuota(loc.Get("workspace storage quota is reached"))
	case errors.Is(err, filesPkg.ErrTooLarge):
		return resterrors.NewPayloadTooLarge(loc.Get("file exceeds the maximum upload size"))
	case errors.Is(err, filesPkg.ErrUnsupportedMIME):
		return resterrors.NewUnsupportedMediaType(loc.Get("this media type is not accepted"))
	case errors.Is(err, filesPkg.ErrContentMismatch):
		return resterrors.NewUnsupportedMediaType(
			loc.Get("uploaded content does not match its declared media type"),
		)
	case errors.Is(err, filesPkg.ErrAttached):
		return resterrors.NewConflict(loc.Get("this file is attached to a message; delete the message instead"))
	case errors.Is(err, filesPkg.ErrNotPending):
		return resterrors.NewConflict(loc.Get("this file already has its content"))
	case errors.Is(err, filesPkg.ErrNotReady):
		return resterrors.NewConflict(loc.Get("this file has no content yet"))
	case errors.Is(err, filesPkg.ErrNoStorage):
		return resterrors.NewNoStorage(loc.Get("no storage is available to hold this file"))
	default:
		return fmt.Errorf("%s: %w", wrap, err)
	}
}
