package users

import (
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// GetInput is the input for listing and searching users.
type GetInput struct {
	auth.AuthenticatedInstanceAdmin
	route.PaginationInput

	Email     string         `query:"email"      transform:"lowercase,trimSpaces" description:"search users by email"`
	Workspace types.NullIDV7 `query:"workspace"                                   description:"Only the current members of this workspace"`
	Order     string         `query:"order"                                                                                                          default:"creation" validate:"omitempty,oneof=creation email role active"`
	OrderDesc bool           `query:"order_desc"`
	Bots      bool           `query:"bots"                                        description:"Lists the bots of the integrations instead of people"`
}

// GetByIDInput is the input for retrieving a user by its identifier.
type GetByIDInput struct {
	auth.AuthenticatedInstanceAdmin

	Details bool       `query:"details" description:"Get user details"`
	ID      types.IDV7 `                description:"Identifier of the user" path:"user_id"`
}

// GetWorkspacesInput is the input for listing a user's workspace memberships.
type GetWorkspacesInput struct {
	auth.AuthenticatedUser

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// PostInput is the input for creating a new user.
type PostInput struct {
	auth.AuthenticatedInstanceAdmin

	Email         string            `json:"email"                   validate:"required,email,max=255" transform:"lowercase,trimSpaces" description:"Email address of the person"`
	Title         *string           `json:"title,omitzero"          validate:"omitempty,max=8"                                         description:"Title (civility)"`
	FirstName     string            `json:"first_name"              validate:"required,max=128"       transform:"trimSpaces"           description:"First name"`
	MiddleName    *string           `json:"middle_name,omitzero"    validate:"omitempty,max=128"                                       description:"Middle name"`
	LastName      string            `json:"last_name"               validate:"required,max=128"       transform:"trimSpaces"           description:"Last name"`
	NickName      *string           `json:"nickname,omitzero"       validate:"omitempty,max=64"                                        description:"Nickname"`
	Locale        repository.Locale `json:"locale,omitempty"                                                                           description:"Language of the account (default: the first workspace's default language)"`
	InstanceAdmin bool              `json:"instance_admin,omitzero"                                                                    description:"Make the user an instance administrator"`
	Workspaces    []types.IDV7      `json:"workspaces"              validate:"required,min=1,max=50"                                   description:"Workspaces the user joins as a member, with these names; the invitation is for the first"`
}

// PatchByIDInput is the input for updating a user by its identifier.
type PatchByIDInput struct {
	auth.AuthenticatedInstanceAdmin

	ID            types.IDV7          `path:"user_id" description:"Identifier of the user"`
	Password      *string             `               description:"New password"                                                             json:"password,omitzero"`
	InstanceAdmin *bool               `               description:"Instance administrator flag"                                              json:"instance_admin,omitzero"`
	Active        *bool               `               description:"Active flag"                                                              json:"active,omitzero"`
	Locale        *repository.Locale  `               description:"User locale"                                                              json:"locale,omitzero"`
	TimeZone      types.Patch[string] `               description:"IANA time zone (e.g. Europe/Paris); null clears it: the device's is used" json:"time_zone,omitzero"`
}

// PatchMeInput is the input for the session user changing their own
// preferences.
type PatchMeInput struct {
	auth.AuthenticatedUser

	TimeZone types.Patch[string] `description:"IANA time zone (e.g. Europe/Paris); null clears it: the device's is used"                                 json:"time_zone,omitzero"`
	Locale   *repository.Locale  `description:"Language of what the server writes for the user (emails, calendar feeds): a supported locale, e.g. fr_FR" json:"locale,omitzero"`
}

// PatchNamesInput is the input for updating a user's names in the instance.
type PatchNamesInput struct {
	auth.AuthenticatedInstanceAdmin

	ID         types.IDV7 `path:"user_id" description:"Identifier of the user"`
	Title      *string    `               description:"Title"                  json:"title,omitzero"       validate:"omitempty,max=8"`
	FirstName  *string    `               description:"First name"             json:"first_name,omitzero"  validate:"omitempty,max=128"`
	MiddleName *string    `               description:"Middle name"            json:"middle_name,omitzero" validate:"omitempty,max=128"`
	LastName   *string    `               description:"Last name"              json:"last_name,omitzero"   validate:"omitempty,max=128"`
	NickName   *string    `               description:"Nickname"               json:"nickname,omitzero"    validate:"omitempty,max=64"`
}

// PatchNamesByIDInput is the input for updating a user's names in a
// workspace, or in the instance without one.
type PatchNamesByIDInput struct {
	auth.AuthenticatedInstanceAdmin

	ID         types.IDV7     `path:"user_id"   description:"Identifier of the user"`
	Workspace  types.NullIDV7 `path:"workspace" description:"Workspace identifier, empty for instance names"`
	Title      *string        `                 description:"Title"                                          json:"title,omitzero"       validate:"omitempty,max=8"`
	FirstName  *string        `                 description:"First name"                                     json:"first_name,omitzero"  validate:"omitempty,max=128"`
	MiddleName *string        `                 description:"Middle name"                                    json:"middle_name,omitzero" validate:"omitempty,max=128"`
	LastName   *string        `                 description:"Last name"                                      json:"last_name,omitzero"   validate:"omitempty,max=128"`
	NickName   *string        `                 description:"Nickname"                                       json:"nickname,omitzero"    validate:"omitempty,max=64"`
}

// ActivatePatchInput is the input for an invited person choosing their
// password, which activates their account.
type ActivatePatchInput struct {
	auth.MaybeAuthenticatedUser
	workspace.OptionalWorkspace

	Password  string `json:"password"       validate:"required" description:"Password to set"`
	Token     string `json:"token"          validate:"required" description:"Token of the invitation link"`
	Long      bool   `json:"long,omitempty"                     description:"Open a long session (remember me), like long when signing in"`
	UserAgent string `                      validate:"max=1024" description:"The browser's user agent: names the session in the user's sessions list" header:"User-Agent"`
	Client    string `                                          description:"What the client is, as <kind>/<version> (see POST /sessions)"            header:"X-BusyPeople-Client"`
	Device    string `                                          description:"The name of the device the app runs on (see POST /sessions)"             header:"X-BusyPeople-Device"`
}

// RecoverPatchInput is the input for user credentials recovery PATCH.
type RecoverPatchInput struct {
	auth.MaybeAuthenticatedUser
	workspace.OptionalWorkspace

	Password             string `json:"password"                          validate:"required"`
	Token                string `json:"token"                             validate:"required"`
	SignOutOtherSessions bool   `json:"sign_out_other_sessions,omitempty"                     description:"Sign out every session of the user (reason password_reset); false when left out"`
}

// PatchMePasswordInput changes the caller's own password.
type PatchMePasswordInput struct {
	auth.AuthenticatedUser

	CurrentPassword      string `json:"current_password"                  validate:"max=1024"          description:"The user's current password; left out to set a first password on an account without one"`
	Password             string `json:"password"                          validate:"required,max=1024" description:"The new password, checked against the instance's password rules (auth.password.* settings)"`
	SignOutOtherSessions bool   `json:"sign_out_other_sessions,omitempty"                              description:"Sign out every other session of the user (reason password_changed); the current one stays. False when left out"`
}

// GetMeSessionsInput lists the caller's sessions.
type GetMeSessionsInput struct {
	auth.AuthenticatedUser
	route.PaginationInput
}

// DeleteMeSessionInput ends one of the caller's sessions.
type DeleteMeSessionInput struct {
	auth.AuthenticatedUser

	ID types.IDV7 `path:"session_id" description:"Identifier of the session"`
}

// DeleteMeSessionsInput ends every session of the caller but the current
// one.
type DeleteMeSessionsInput struct {
	auth.AuthenticatedUser
}

// DeleteSessionsByIDInput signs a user out of every session, by an
// instance admin.
type DeleteSessionsByIDInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// RecoverPostInput is the input for user credentials recovery POST.
type RecoverPostInput struct {
	auth.MaybeAuthenticatedUser
	workspace.OptionalWorkspace

	Email string `json:"email" validate:"required,email" transform:"lowercase,trimSpaces"`
}

// GetOnboardingInput reads the caller's checklist in the session workspace.
type GetOnboardingInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PatchOnboardingInput changes the caller's checklist in the session
// workspace: one of skip, unskip, done, dismiss or reset.
type PatchOnboardingInput struct {
	workspace.AuthenticatedWorkspaceUser

	Skip    string `json:"skip,omitempty"    description:"A step to skip: profile, time_zone, encryption, calls, palette, projects, calendar_app or hello; a step done stays done" validate:"omitempty,max=32"`
	Unskip  string `json:"unskip,omitempty"  description:"A skipped step to bring back"                                                                                            validate:"omitempty,max=32"`
	Done    string `json:"done,omitempty"    description:"A step the client reports done, which the server cannot read: calls or palette"                                          validate:"omitempty,max=32"`
	Dismiss *bool  `json:"dismiss,omitempty" description:"true hides the checklist, false brings it back"`
	Reset   *bool  `json:"reset,omitempty"   description:"true starts the checklist over: skipped steps, dismissal and completion are forgotten, its steps read live again"`
}
