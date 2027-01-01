package files

import (
	"errors"

	"busypeople.tech/server/pkg/types"
)

// ErrAttached is returned when changing a chat file attached to a
// message: it goes with its message, or out of it with an edit first.
var ErrAttached = errors.New("file is attached to a message")

// RequireInWorkspace checks a file belongs to the workspace, reporting
// [ErrNoSuchFile] otherwise. File ids are shared between workspaces in one
// table: answering "that exists but is not yours" would let any member
// probe for the ids of others.
func RequireInWorkspace(f *File, workspace types.IDV7) error {
	if !f.Workspace().Equal(workspace) {
		return ErrNoSuchFile
	}
	return nil
}

// RequireWriter checks a user may upload a file's content or delete it.
// A chat file or a call background is its uploader's ([ErrNoSuchFile] to
// anyone else), and a chat file only until it is sent ([ErrAttached]), or
// once an edit took it out of its message.
// Other files have no rule of their own.
//
// Reading a chat file or a background follows the chats' rules
// (chats.CheckFileAccess, chats.CheckBackgroundFileAccess).
func RequireWriter(f *File, user types.IDV7) error {
	if !f.Chat().Valid && !f.Background() {
		return nil
	}
	if up := f.Uploader(); !up.Valid || up.IDV7 != user {
		return ErrNoSuchFile
	}
	if f.Chat().Valid && f.ChatMessage().Valid && !f.Removed() {
		return ErrAttached
	}
	return nil
}
