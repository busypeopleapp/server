package saas

import (
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/saas"
)

// PlanInput names a managed plan.
type PlanInput struct {
	saas.AuthenticatedSaaS

	ExternalID string `path:"external_id" validate:"required,max=255" description:"Identifier of the plan in the SaaS"`
}

// PutPlanInput is a managed plan as the SaaS wants it.
type PutPlanInput struct {
	saas.AuthenticatedSaaS

	ExternalID       string           `path:"external_id" validate:"required,max=255"       description:"Identifier of the plan in the SaaS"`
	Name             string           `                   validate:"required,min=1,max=256" description:"Plan name, unique on the instance"                                                 json:"name"                       transform:"trimSpaces"`
	Description      *string          `                   validate:"omitempty,max=2000"     description:"Description of the plan, for instance admins (null = none)"                        json:"description,omitzero"`
	Users            *int32           `                   validate:"omitempty,min=0"        description:"Maximum number of users (null = unlimited)"                                        json:"users,omitzero"`
	Storage          *int64           `                   validate:"omitempty,min=0"        description:"Maximum storage in bytes (null = unlimited)"                                       json:"storage,omitzero"`
	Messages         *int64           `                   validate:"omitempty,min=0"        description:"Maximum number of messages (null = unlimited)"                                     json:"messages,omitzero"`
	Projects         *int32           `                   validate:"omitempty,min=0"        description:"Maximum number of projects (null = unlimited)"                                     json:"projects,omitzero"`
	Documents        *int32           `                   validate:"omitempty,min=0"        description:"Maximum number of documents (null = unlimited)"                                    json:"documents,omitzero"`
	CallParticipants *int32           `                   validate:"omitempty,min=2"        description:"Most people in a call (null = unlimited)"                                          json:"call_participants,omitzero"`
	CallHours        *int32           `                   validate:"omitempty,min=0"        description:"Most hours of calls (voice or video) per calendar month, UTC (null = unlimited)"   json:"call_hours,omitzero"`
	Features         []string         `                                                     description:"Features the plan includes; a feature left out is not available to its workspaces" json:"features,omitzero"`
	Limits           map[string]int64 `                                                     description:"Limits the plan sets on workspace settings, by key; a key left out is not limited" json:"limits,omitzero"`
}

// WorkspaceInput names a managed workspace.
type WorkspaceInput struct {
	saas.AuthenticatedSaaS

	ExternalID string `path:"external_id" validate:"required,max=255" description:"Identifier of the workspace in the SaaS"`
}

// PutWorkspaceInput is a managed workspace as the SaaS wants it.
type PutWorkspaceInput struct {
	saas.AuthenticatedSaaS

	ExternalID string     `path:"external_id" validate:"required,max=255"                       description:"Identifier of the workspace in the SaaS"`
	Name       string     `                   validate:"required,max=64"                        description:"Workspace name"                                                                                              json:"name"          transform:"trimSpaces"`
	Slug       string     `                   validate:"required,max=128"                       description:"Workspace slug, its address: <slug>.<domain>"                                                                json:"slug"          transform:"trimSpaces,lowercase"`
	Plan       *string    `                   validate:"omitempty,min=1,max=255"                description:"Identifier in the SaaS of the workspace's plan, put first (null = none: unlimited)"                          json:"plan,omitzero"`
	State      string     `                   validate:"required,oneof=active read_only locked" description:"What its members may do: everything (active), only read (read_only), or only leave with their data (locked)" json:"state"`
	Owner      OwnerInput `                                                                     description:"The buyer, made an admin of the workspace"                                                                   json:"owner"`
}

// OwnerInput is the owner the SaaS names for a workspace.
type OwnerInput struct {
	Email     string             `json:"email"           validate:"required,email,max=256" description:"Email address of the owner's account, created when there is none"`
	FirstName string             `json:"first_name"      validate:"required,max=128"       description:"Owner's first name"`
	LastName  string             `json:"last_name"       validate:"required,max=128"       description:"Owner's last name"`
	Locale    *repository.Locale `json:"locale,omitzero"                                   description:"Language of an account created for the owner (default: the instance's); ignored for an existing one"`
}

// PutIntegrationInput names an integration a managed workspace must have.
type PutIntegrationInput struct {
	saas.AuthenticatedSaaS

	ExternalID  string `path:"external_id" validate:"required,max=255"  description:"Identifier of the workspace in the SaaS"`
	ManifestURL string `                   validate:"required,max=2048" description:"URL of the integration's manifest"       json:"manifest_url" transform:"trimSpaces"`
}

// PlanCheckInput names a managed workspace and a plan to check it
// against.
type PlanCheckInput struct {
	saas.AuthenticatedSaaS

	ExternalID string `path:"external_id" validate:"required,max=255" description:"Identifier of the workspace in the SaaS"`
	Plan       string `                   validate:"required,max=255" description:"Identifier in the SaaS of the plan to check, put first" json:"plan"`
}

// SlugInput names a workspace slug.
type SlugInput struct {
	saas.AuthenticatedSaaS

	Slug string `path:"slug" validate:"required" description:"Workspace slug, its address: <slug>.<domain>"`
}

// UsageInput is the input of the usage.
type UsageInput struct {
	saas.AuthenticatedSaaS
}
