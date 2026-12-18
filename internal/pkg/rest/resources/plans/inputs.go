package plans

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// ListInput is the input for listing and searching plans.
type ListInput struct {
	auth.AuthenticatedInstanceAdmin
	route.PaginationInput

	Name      string `query:"name"       description:"Search plans by name"`
	Order     string `query:"order"      description:"Sort order: updated (default), name" default:"updated" validate:"omitempty,oneof=updated name"`
	OrderDesc bool   `query:"order_desc"`
}

// GetInput is the input for retrieving a plan by its identifier.
type GetInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the plan"`
}

// PostInput is the input for creating a new plan.
type PostInput struct {
	auth.AuthenticatedInstanceAdmin

	Name             string           `json:"name"                       validate:"required,min=1,max=256" description:"Plan name"`
	Users            *int32           `json:"users,omitzero"             validate:"omitempty,min=0"        description:"Maximum number of users (null = unlimited)"`
	Storage          *int64           `json:"storage,omitzero"           validate:"omitempty,min=0"        description:"Maximum storage in bytes (null = unlimited)"`
	Messages         *int64           `json:"messages,omitzero"          validate:"omitempty,min=0"        description:"Maximum number of messages (null = unlimited)"`
	Projects         *int32           `json:"projects,omitzero"          validate:"omitempty,min=0"        description:"Maximum number of projects (null = unlimited)"`
	Documents        *int32           `json:"documents,omitzero"         validate:"omitempty,min=0"        description:"Maximum number of documents (null = unlimited)"`
	CallParticipants *int32           `json:"call_participants,omitzero" validate:"omitempty,min=2"        description:"Most people in a call (null = unlimited)"`
	CallHours        *int32           `json:"call_hours,omitzero"        validate:"omitempty,min=0"        description:"Most hours of calls (voice or video) per calendar month, UTC (null = unlimited)"`
	Description      *string          `json:"description,omitzero"       validate:"omitempty,max=2000"     description:"Description of the plan, for instance admins (optional)"`
	Features         []string         `json:"features,omitzero"                                            description:"Features the plan includes (see GET /plans/features); a feature left out is not available to its workspaces"`
	Limits           map[string]int64 `json:"limits,omitzero"                                              description:"Limits the plan sets on workspace settings, by key (see GET /plans/limits); a key left out is not limited"`
}

// PatchInput is the input for updating a plan.
type PatchInput struct {
	auth.AuthenticatedInstanceAdmin

	ID               types.IDV7        `path:"id" description:"Identifier of the plan"`
	Name             *string           `          description:"Plan name"                                                                                                                    json:"name,omitzero"              validate:"omitempty,min=1,max=256"`
	Users            *int32            `          description:"Maximum number of users (null = no change, negative = remove limit)"                                                          json:"users,omitzero"             validate:"omitempty,min=-1"`
	Storage          *int64            `          description:"Maximum storage in bytes (null = no change, negative = remove limit)"                                                         json:"storage,omitzero"           validate:"omitempty,min=-1"`
	Messages         *int64            `          description:"Maximum number of messages (null = no change, negative = remove limit)"                                                       json:"messages,omitzero"          validate:"omitempty,min=-1"`
	Projects         *int32            `          description:"Maximum number of projects (null = no change, negative = remove limit)"                                                       json:"projects,omitzero"          validate:"omitempty,min=-1"`
	Documents        *int32            `          description:"Maximum number of documents (null = no change, negative = remove limit)"                                                      json:"documents,omitzero"         validate:"omitempty,min=-1"`
	CallParticipants *int32            `          description:"Most people in a call (null = no change, negative = remove limit)"                                                            json:"call_participants,omitzero" validate:"omitempty,min=-1,ne=0,ne=1"`
	CallHours        *int32            `          description:"Most hours of calls (voice or video) per calendar month, UTC (null = no change, negative = remove limit)"                     json:"call_hours,omitzero"        validate:"omitempty,min=-1"`
	Description      *string           `          description:"Description of the plan (null = no change, empty = remove it)"                                                                json:"description,omitzero"       validate:"omitempty,max=2000"`
	Features         *[]string         `          description:"Features the plan includes, replacing the current ones (null = no change)"                                                    json:"features,omitzero"`
	Limits           map[string]*int64 `          description:"Limits on workspace settings to change, by key: a value sets it, null or a negative value removes it; keys left out are kept" json:"limits,omitzero"`
}

// DeleteInput is the input for deleting a plan.
type DeleteInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the plan"`
}

// EntriesInput is the input for listing plan features or limits.
type EntriesInput struct {
	auth.AuthenticatedInstanceAdmin
}
