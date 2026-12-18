package exports

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/pkg/types"
)

// CreateInput starts an export of the caller's data in the session
// workspace.
type CreateInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// AdminCreateInput starts an export of a member's data in a workspace, for
// an instance admin.
type AdminCreateInput struct {
	auth.AuthenticatedInstanceAdmin

	WorkspaceID types.IDV7 `path:"id"      description:"Identifier of the workspace"`
	UserID      types.IDV7 `path:"user_id" description:"Identifier of the member"`
}

// ListInput lists the caller's exports.
type ListInput struct {
	auth.AuthenticatedUser
}

// ContentInput downloads one of the caller's archives.
type ContentInput struct {
	auth.AuthenticatedUser

	ExportID types.IDV7 `path:"export_id" description:"Identifier of the export"`
}
