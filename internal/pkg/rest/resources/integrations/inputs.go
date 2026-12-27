package integrations

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// ListInput lists the workspace's integrations.
type ListInput struct {
	workspace.AuthenticatedWorkspaceAdmin
}

// IDInput designates an integration of the workspace.
type IDInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ID types.IDV7 `description:"Identifier of the integration" path:"id"`
}

// PreviewInput fetches a manifest.
type PreviewInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ManifestURL string `description:"The https URL of the integration's manifest" json:"manifest_url" validate:"required,max=2048"`
}

// AddInput adds an integration.
type AddInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ManifestURL    string `description:"The https URL of the integration's manifest"                     json:"manifest_url"    validate:"required,max=2048"`
	ManifestDigest string `description:"The digest of the manifest the admin approved, from the preview" json:"manifest_digest" validate:"required,max=128"`
}

// ApproveInput approves the update an integration waits for.
type ApproveInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ID             types.IDV7 `description:"Identifier of the integration"                         path:"id"`
	ManifestDigest string     `description:"The digest of the update the admin approved, as shown"           json:"manifest_digest" validate:"required,max=128"`
}

// ExchangeInput is the setup exchange an integration calls.
type ExchangeInput struct {
	auth.MaybeAuthenticatedUser

	Code string `description:"The single-use code the admin's browser brought to the setup page" json:"code" validate:"required,max=128"`
}

// SettingsExchangeInput is the exchange of a settings code, that an
// integration calls with its access token.
type SettingsExchangeInput struct {
	workspace.AuthenticatedWorkspaceUser

	Code string `description:"The single-use code the admin's browser brought to the settings page" json:"code" validate:"required,max=128"`
}

// LogoInput reads an integration's logo. It is public: an `<img>` sends
// no credentials.
type LogoInput struct {
	auth.MaybeAuthenticatedUser

	ID          types.IDV7 `description:"Identifier of the integration, as a bot member's gives it" path:"id"`
	Size        int        `description:"Largest side of the logo, in pixels (256 when left out)"             query:"size" validate:"omitempty,oneof=64 128 256"`
	IfNoneMatch string     `description:"ETag of the copy the browser has"                                                 validate:"max=256"                    header:"If-None-Match"`
}

// DeliveriesInput pages the webhook deliveries of an integration.
type DeliveriesInput struct {
	workspace.AuthenticatedWorkspaceAdmin
	route.PaginationInput

	ID types.IDV7 `description:"Identifier of the integration" path:"id"`
}

// ScopesInput lists the scopes.
type ScopesInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// CallsInput pages the calls of an integration of the workspace.
type CallsInput struct {
	workspace.AuthenticatedWorkspaceAdmin
	route.PaginationInput

	ID types.IDV7 `description:"Identifier of the integration" path:"id"`
}
