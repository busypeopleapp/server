package projectgroups

import (
	"busypeople.tech/server/internal/pkg/rest/labelsrest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/rest/statusesrest"
	"busypeople.tech/server/pkg/types"
)

// GetInput is the input for listing the project groups of the session
// workspace the caller sees.
type GetInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput
}

// PostInput is the input for creating a project group. Only workspace admins
// may create one; its creator becomes its first admin.
type PostInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Name        string `json:"name"                  description:"Name of the group, unique in the workspace"                                      validate:"required,max=128" transform:"trimSpaces"`
	Description string `json:"description,omitempty" description:"Optional description of the group"                                               validate:"max=1024"`
	LucideIcon  string `json:"lucide_icon,omitempty" description:"Optional lucide icon name of the group"                                          validate:"max=128"`
	Private     bool   `json:"private,omitempty"     description:"Create the group as private (seen only by its members and the workspace admins)"`
}

// GetByIDInput is the input for reading a project group with the projects of
// it the caller sees. A private group is missing (404) to whoever is neither
// its member nor a workspace admin.
type GetByIDInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7 `path:"id" description:"Identifier of the project group"`
	Archived string     `          description:"Archived projects: hide (the default), show or only" query:"archived" validate:"omitempty,oneof=hide show only"`
}

// GetBySlugInput is the input for reading a project group of the session
// workspace by its slug, as GetByIDInput.
type GetBySlugInput struct {
	workspace.AuthenticatedWorkspaceUser

	Slug     string `path:"slug" description:"Slug of the group"`
	Archived string `            description:"Archived projects: hide (the default), show or only" query:"archived" validate:"omitempty,oneof=hide show only"`
}

// PatchIDInput is the input for changing a project group. Omitted fields are
// left as they are. Only its admins and the workspace admins may change it.
type PatchIDInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID          types.IDV7 `path:"id" description:"Identifier of the project group"`
	Name        *string    `          description:"New name of the group"                                                                        json:"name,omitempty"        validate:"omitempty,max=128"`
	Slug        *string    `          description:"New slug of the group: lowercase letters, digits and single hyphens, unique in the workspace" json:"slug,omitempty"        validate:"omitempty,max=128"`
	Description *string    `          description:"New description; empty clears it"                                                             json:"description,omitempty" validate:"omitempty,max=1024"`
	LucideIcon  *string    `          description:"New lucide icon name; empty clears it"                                                        json:"lucide_icon,omitempty" validate:"omitempty,max=128"`
	Private     *bool      `          description:"Make the group private or open"                                                               json:"private,omitempty"`
}

// IDInput is the input of the routes that act on one project group.
type IDInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project group"`
}

// GetMembersInput is the input for searching the members of a project group.
// Filters are optional and combined with AND.
type GetMembersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	ID      types.IDV7   `path:"id" description:"Identifier of the project group"`
	Text    string       `          description:"Words, split on spaces, each found inside the first name, last name, email or nickname, ignoring case and accents; at least 3 characters" query:"text"    transform:"trimSpaces"           validate:"omitempty,min=3"`
	Email   string       `          description:"Exact email match"                                                                                                                        query:"email"   transform:"lowercase,trimSpaces"`
	UserIDs []types.IDV7 `          description:"Restrict to these users (repeat the param)"                                                                                               query:"user_id"                                  validate:"max=50"`
	Admin   bool         `          description:"If true, only return the group admins"                                                                                                    query:"admin"`
}

// MemberInput is the input for adding or removing a member of a project
// group, or granting or revoking their admin flag. Only the group admins and
// the workspace admins may do it.
type MemberInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id"      description:"Identifier of the project group"`
	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// GetLabelsInput lists the label categories of a project group with
// their values: for its members, workspace admins and anyone who sees one
// of its projects.
type GetLabelsInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID     types.IDV7 `path:"id" description:"Identifier of the project group"`
	Counts bool       `          description:"Add, for facets, how many tasks that are not archived, in the group's projects the caller sees, have each value and leave each category unset" query:"counts"`
}

// PostLabelCategoryInput creates a label category of a project group.
// Group / workspace admins only.
type PostLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.CategoryBody

	ID types.IDV7 `path:"id" description:"Identifier of the project group"`
}

// PatchLabelCategoryInput partially updates a label category of a project
// group. Group / workspace admins only.
type PatchLabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.CategoryPatchBody

	ID         types.IDV7 `path:"id"          description:"Identifier of the project group"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// LabelCategoryInput deletes a label category of a project group: the
// tasks of its projects lose its values and their boards filtering on it
// lose it. Group / workspace admins only.
type LabelCategoryInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"          description:"Identifier of the project group"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// PostLabelValueInput adds a value last in a label category of a project
// group. Group / workspace admins only.
type PostLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.ValueBody

	ID         types.IDV7 `path:"id"          description:"Identifier of the project group"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
}

// PatchLabelValueInput partially updates or moves a label value of a
// project group. Group / workspace admins only.
type PatchLabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser
	labelsrest.ValuePatchBody

	ID         types.IDV7 `path:"id"          description:"Identifier of the project group"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
	ValueID    types.IDV7 `path:"value_id"    description:"Identifier of the value"`
}

// LabelValueInput deletes a label value of a project group: the tasks of
// its projects lose it and their boards filtering on it lose it. Group /
// workspace admins only.
type LabelValueInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID         types.IDV7 `path:"id"          description:"Identifier of the project group"`
	CategoryID types.IDV7 `path:"category_id" description:"Identifier of the label category"`
	ValueID    types.IDV7 `path:"value_id"    description:"Identifier of the value"`
}

// GetTaskStatusesInput lists the task statuses of a project group.
type GetTaskStatusesInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID types.IDV7 `path:"id" description:"Identifier of the project group"`
}

// PostTaskStatusInput creates a task status of a project group. Group /
// workspace admins only.
type PostTaskStatusInput struct {
	workspace.AuthenticatedWorkspaceUser
	statusesrest.StatusBody

	ID types.IDV7 `path:"id" description:"Identifier of the project group"`
}

// PatchTaskStatusInput partially updates a task status of a project
// group. Group / workspace admins only.
type PatchTaskStatusInput struct {
	workspace.AuthenticatedWorkspaceUser
	statusesrest.StatusPatchBody

	ID       types.IDV7 `path:"id"        description:"Identifier of the project group"`
	StatusID types.IDV7 `path:"status_id" description:"Identifier of the task status"`
}

// TaskStatusInput deletes a task status of a project group. Group /
// workspace admins only.
type TaskStatusInput struct {
	workspace.AuthenticatedWorkspaceUser

	ID       types.IDV7 `path:"id"        description:"Identifier of the project group"`
	StatusID types.IDV7 `path:"status_id" description:"Identifier of the task status"`
}
