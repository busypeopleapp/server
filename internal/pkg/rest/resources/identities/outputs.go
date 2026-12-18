package identities

import (
	"time"

	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

// IdentityOutput is an identity linked to the account.
type IdentityOutput struct {
	ID         types.IDV7                `json:"id"         validate:"required"`
	Provider   string                    `json:"provider"   validate:"required" description:"The provider: google, apple, microsoft, linkedin or github, or oidc:<id>, saml:<id> or ldap:<id> for a workspace's identity provider" example:"google"`
	Name       string                    `json:"name"                           description:"The provider's name, or the workspace's identity provider's"                                                                          example:"Google"`
	Connection *IdentityConnectionOutput `json:"connection"                     description:"The workspace connection of an enterprise identity; null for a social provider"`
	Email      string                    `json:"email"                          description:"The email the provider gave at the last sign-in"`
	Created    time.Time                 `json:"created"    validate:"required"`
	LastUsed   *time.Time                `json:"last_used"`
	Removable  bool                      `json:"removable"                      description:"Whether it can be unlinked: the account keeps a password or another identity"`
}

// IdentityConnectionOutput is the workspace connection of an identity.
type IdentityConnectionOutput struct {
	ID        types.IDV7 `json:"id"        validate:"required"`
	Workspace types.IDV7 `json:"workspace" validate:"required" description:"Its workspace"`
	Name      string     `json:"name"                          description:"Its name, empty once removed"`
}

// ListOutput lists the identities, oldest first.
type ListOutput struct {
	List []IdentityOutput `json:"list" validate:"required"`
}

func getIdentityOutput(id signin.LinkedIdentity) IdentityOutput {
	out := IdentityOutput{
		ID:        id.ID,
		Provider:  id.Provider,
		Name:      signin.ProviderName(id.Provider),
		Email:     id.Email,
		Created:   id.Created,
		LastUsed:  id.LastUsed,
		Removable: id.Removable,
	}
	if c := id.Connection; c != nil {
		out.Name = c.Name
		out.Connection = &IdentityConnectionOutput{ID: c.ID, Workspace: c.Workspace, Name: c.Name}
	}
	return out
}
