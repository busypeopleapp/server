package oauth

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// RequestInput reads an authorization request.
type RequestInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID string `description:"Identifier of the authorization request" path:"id" validate:"required,max=128"`
}

// AnswerInput answers an authorization request.
type AnswerInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID      string   `description:"Identifier of the authorization request"                                                                                                                        path:"id" validate:"required,max=128"`
	Approve bool     `description:"Whether the user approves the app"                                                                                                                                                                                               json:"approve"`
	Scopes  []string `description:"Approved scopes, a non-empty subset of the requested ones with the resource's base scope, such as mcp:read (all requested when left out; ignored when denying)"           validate:"omitempty,min=1,max=16,dive,required,max=64" json:"scopes,omitempty"`
}

// GrantsInput lists the caller's grants.
type GrantsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// GrantInput designates a grant of the caller.
type GrantInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `description:"Identifier of the grant" path:"id"`
}

// ClientLogoInput reads an app's logo. It is public: an `<img>` sends no
// credentials.
type ClientLogoInput struct {
	auth.MaybeAuthenticatedUser

	ID          types.IDV7 `description:"Identifier of the client, as in the client of a request or a grant" path:"id"`
	Size        int        `description:"Largest side of the logo, in pixels (256 when left out)"                      query:"size" validate:"omitempty,oneof=64 128 256"`
	IfNoneMatch string     `description:"ETag of the copy the browser has"                                                          validate:"max=256"                    header:"If-None-Match"`
}

// CallsInput pages the calls of a grant of the caller.
type CallsInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID types.IDV7 `description:"Identifier of the grant" path:"id"`
}
