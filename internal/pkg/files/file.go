package files

import (
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// File represents an uploaded file (its DB row, not its content).
type File struct {
	data *repository.File
}

// Variant represents a derived rendition of a file — currently only
// thumbnails.
type Variant struct {
	data *repository.FilesVariant
}

// FromDB creates a File from a *repository.File row.
func FromDB(data *repository.File) *File {
	return &File{data: data}
}

// VariantFromDB creates a Variant from a *repository.FilesVariant row.
func VariantFromDB(data *repository.FilesVariant) *Variant {
	return &Variant{data: data}
}

// Background tells whether the file is a call background image, readable
// by its uploader or, once shared, the workspace.
func (f *File) Background() bool { return f.data.Background }

// Chat returns the chat the file was registered for. A chat file is
// readable by that chat's members only; invalid for workspace files.
func (f *File) Chat() types.NullIDV7 { return f.data.Chat }

// ChatMessage returns the chat message the file is attached to; invalid
// until the message is sent, and for workspace files.
func (f *File) ChatMessage() types.NullIDV7 { return f.data.ChatMessage }

// ContentHash returns the SHA-256 of the stored bytes, or nil while the
// file is still pending.
func (f *File) ContentHash() []byte { return f.data.ContentHash }

// CreatedAt returns when the file metadata was registered.
func (f *File) CreatedAt() time.Time { return f.data.CreatedAt }

// DeclaredBytes returns the size the client announced at registration.
// It is what the quota reserves until the real size is known.
func (f *File) DeclaredBytes() int64 { return f.data.DeclaredBytes }

// Dimensions returns the pixel width and height of the original image.
// The boolean is false when the file is not an image this build can
// decode, or is still pending.
func (f *File) Dimensions() (int32, int32, bool) {
	if !f.data.Width.Valid || !f.data.Height.Valid {
		return 0, 0, false
	}
	return f.data.Width.Int32, f.data.Height.Int32, true
}

// ID returns the identifier of the file.
func (f *File) ID() types.IDV7 { return f.data.ID }

// IsReady reports whether the bytes have landed.
func (f *File) IsReady() bool { return f.data.Status == repository.FileStatusReady }

// MimeType returns the media type of the file.
func (f *File) MimeType() string { return f.data.MimeType }

// Name returns the display name of the file.
func (f *File) Name() string { return f.data.Name }

// Path returns the object path within the storage backend.
func (f *File) Path() string { return f.data.Path }

// SizeBytes returns the measured size of the stored bytes, or 0 while the
// file is still pending.
func (f *File) SizeBytes() int64 { return f.data.SizeBytes }

// Status returns the lifecycle status of the file.
func (f *File) Status() repository.FileStatus { return f.data.Status }

// Storage returns the identifier of the storage holding the bytes.
func (f *File) Storage() types.IDV7 { return f.data.Storage }

// UploadedAt returns when the bytes landed, or nil while still pending.
func (f *File) UploadedAt() *time.Time {
	if !f.data.UploadedAt.Valid {
		return nil
	}
	return &f.data.UploadedAt.Time
}

// ProfilePicture tells whether the file is a member's profile picture,
// readable by the workspace's members and changed only through the member
// picture routes.
func (f *File) ProfilePicture() bool { return f.data.ProfilePicture }

// Removed tells whether an edit took the chat file out of its message
// ([File.ChatMessage]): the chat's members no longer read it.
func (f *File) Removed() bool { return f.data.RemovedAt.Valid }

// Emoji tells whether the file is a custom emoji's image, readable by the
// workspace's members and changed only through the emoji routes.
func (f *File) Emoji() bool { return f.data.Emoji }

// Uploader returns the identifier of the user who registered the file. It
// is invalid when that account has since been deleted.
func (f *File) Uploader() types.NullIDV7 { return f.data.Uploader }

// Workspace returns the identifier of the owning workspace.
func (f *File) Workspace() types.IDV7 { return f.data.Workspace }

// CreatedAt returns when the variant was generated.
func (v *Variant) CreatedAt() time.Time { return v.data.CreatedAt }

// Height returns the pixel height of the variant.
func (v *Variant) Height() int32 { return v.data.Height }

// ID returns the identifier of the variant.
func (v *Variant) ID() types.IDV7 { return v.data.ID }

// Kind returns the kind of rendition.
func (v *Variant) Kind() repository.FileVariantKind { return v.data.Kind }

// MimeType returns the media type of the variant.
func (v *Variant) MimeType() string { return v.data.MimeType }

// Path returns the object path of the variant within the storage backend.
func (v *Variant) Path() string { return v.data.Path }

// SizeBytes returns the size of the variant in bytes.
func (v *Variant) SizeBytes() int64 { return v.data.SizeBytes }

// Width returns the pixel width of the variant.
func (v *Variant) Width() int32 { return v.data.Width }

// objectPath returns where a file's bytes live inside its storage.
//
// Every component is server-generated: no part of a client-supplied name
// reaches the backend, which keeps traversal and encoding games out of
// reach regardless of what the driver does with the string. Grouping by
// workspace keeps a local-filesystem backend browsable and makes a
// per-workspace purge a single prefix delete.
//
// Both the workspace and the file directory are sharded under three
// levels of two hex characters (see [shardedID]), so no directory of a
// disk-backed storage grows past 256 sub-directories per level.
func objectPath(workspace, file types.IDV7) string {
	return "workspaces/" + shardedID(workspace) + "/" + shardedID(file)
}

// shardedID returns `id` prefixed by three directory levels taken from its
// last six hex characters, last pair first:
// `...-7efe683205ba` → `ba/05/32/...-7efe683205ba`.
//
// The trailing characters are used because they are random in a UUIDv7,
// whereas the leading ones encode its creation time and barely change
// from one id to the next, which would pile every entry into the same
// few directories.
func shardedID(id types.IDV7) string {
	s := id.String()
	n := len(s)
	return s[n-2:] + "/" + s[n-4:n-2] + "/" + s[n-6:n-4] + "/" + s
}

// variantPath returns where a derived rendition lives. Variants sit under
// their source file's own prefix so deleting a file's bytes is a single
// subtree removal.
//
// It derives from the source's stored path rather than from its ids, so a
// file written under an earlier layout keeps its renditions beside it.
func variantPath(filePath string, kind repository.FileVariantKind, width int32) string {
	return fmt.Sprintf("%s.variants/%s-%d", filePath, kind, width)
}
