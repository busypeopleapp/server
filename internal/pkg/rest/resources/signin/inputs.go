package signin

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/pkg/types"
)

// GetProvidersInput lists the providers, for instance admins.
type GetProvidersInput struct {
	auth.AuthenticatedInstanceAdmin
}

// PostSSOLinkInput asks for a start URL for the signed-in user, at one of
// the workspace's identity providers.
type PostSSOLinkInput struct {
	workspace.AuthenticatedWorkspaceUser

	Connection types.IDV7 `path:"connection" description:"The workspace's identity provider"`
	Intent     string     `                  description:"link: link an identity at the identity provider to the account; reauth: confirm it is the user" validate:"required,oneof=link reauth" json:"intent"`
	Return     string     `                  description:"A path of the web app to go back to"                                                            validate:"max=512"                    json:"return,omitempty"`
}

// PostLinkInput asks for a start URL for the signed-in user.
type PostLinkInput struct {
	workspace.AuthenticatedWorkspaceUser

	Provider string `path:"provider" validate:"required,oneof=google apple microsoft linkedin github" description:"The provider"`
	Intent   string `                validate:"required,oneof=link reauth"                            description:"link: link an identity at the provider to the account; reauth: confirm it is the user" json:"intent"`
	Return   string `                validate:"max=512"                                               description:"A path of the web app to go back to"                                                   json:"return,omitempty"`
}
