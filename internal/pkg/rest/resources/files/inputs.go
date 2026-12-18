package files

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// ListInput is the input for listing and searching a workspace's files.
type ListInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Name     string `query:"name"      description:"Search files by name"`
	Mime     string `query:"mime"      description:"Filter by media type tree, e.g. image/"`
	Status   string `query:"status"    description:"Filter by status"                       validate:"omitempty,oneof=pending ready"`
	OrderAsc bool   `query:"order_asc" description:"List oldest first instead of newest"`
}

// GetInput is the input for retrieving a file by its identifier.
type GetInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the file"`
}

// PostInput is the input for registering a file ahead of its upload.
//
// The size is a declaration, not a guarantee: it is what the quota
// reserves, and the upload re-measures the body and re-checks the result.
type PostInput struct {
	workspace.AuthenticatedWorkspaceUser

	Name     string `json:"name"      validate:"required,min=1,max=255" description:"File display name"`
	MimeType string `json:"mime_type" validate:"required,min=1,max=255" description:"Declared media type of the content"`
	Size     int64  `json:"size"      validate:"min=0"                  description:"Announced size of the content, in bytes"`
	// Chat registers the file for a chat message: only the chat's members
	// will read it.
	Chat *types.IDV7 `json:"chat,omitempty" description:"Chat the file is for; only its members read it, and it is left out of the workspace's file list"`
	// Background registers a call background image, made a background
	// with POST /chats/backgrounds.
	Background bool `json:"background,omitempty" description:"The file is a call background image (JPEG, PNG or WebP, up to 10 MB): read by its uploader, or the workspace once shared, and left out of the workspace's file list"`
}

// PutContentInput is the input for uploading a pending file's bytes.
//
// The body is deliberately absent from this struct: the route is
// registered without WithDecodeBody so the raw stream reaches the handler
// untouched, rather than being buffered and decoded as JSON.
type PutContentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the file"`
}

// PutUploadInput is the input for uploading a pending file's bytes
// through an upload link: its token is the only credential.
type PutUploadInput struct {
	auth.MaybeAuthenticatedUser

	Token string `path:"token" validate:"required,max=512" description:"Token of the upload link"`
}

// GetContentInput is the input for downloading a file's bytes.
type GetContentInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the file"`
}

// GetVariantInput is the input for downloading a derived rendition.
type GetVariantInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID    types.IDV7 `path:"id"    description:"Identifier of the file"`
	Kind  string     `path:"kind"  description:"Kind of rendition"      validate:"required,oneof=thumbnail avatar"`
	Width int32      `path:"width" description:"Width of the rendition" validate:"required,min=1"`
}

// DeleteInput is the input for deleting a file.
type DeleteInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the file"`
}
