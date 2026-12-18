package guests

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// ListInput pages the invitations of the workspace.
type ListInput struct {
	workspace.AuthenticatedWorkspaceAdmin
	route.PaginationInput

	State string `query:"state" validate:"omitempty,oneof=pending accepted expired revoked" description:"Only the invitations in this state: pending, accepted, expired or revoked"`
}

// InvitationInput names an invitation of the workspace.
type InvitationInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the invitation"`
}
