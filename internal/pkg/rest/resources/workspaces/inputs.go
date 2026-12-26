package workspaces

import (
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/types"
)

// GetInput is the input for listing and searching workspaces.
type GetInput struct {
	auth.AuthenticatedInstanceAdmin
	route.PaginationInput

	Name string `query:"name" transform:"trimSpaces"           description:"search workspaces by name"`
	Slug string `query:"slug" transform:"trimSpaces,lowercase" description:"search workspaces by slug"`
	// Deleted is a tri-state filter: nil keeps both.
	Deleted *bool `query:"deleted" description:"true: only deleted workspaces, waiting for their purge; false: only workspaces in use; omitted: both, those in use first"`
}

// GetByIDInput is the input for retrieving a workspace by its identifier.
type GetByIDInput struct {
	auth.MaybeAuthenticatedUser

	ID types.IDV7 `path:"id" description:"Identifier of the workspace"`
}

// GetBySlugInput is the input for retrieving a workspace by its slug.
type GetBySlugInput struct {
	auth.MaybeAuthenticatedUser

	Slug string `path:"slug" description:"Slug of the workspace"`
}

// PostInput is the input for creating a new workspace.
type PostInput struct {
	auth.AuthenticatedInstanceAdmin

	Name        string            `json:"name"                  description:"New workspace name"                                                                                                                                                         validate:"required,max=64"`
	Slug        string            `json:"slug,omitempty"        description:"New workspace slug, if not specified, will be generated from name"                                                                                                          validate:"max=128"`
	Description string            `json:"description,omitempty" description:"New workspace description"`
	Plan        types.NullIDV7    `json:"plan,omitzero"         description:"Plan identifier to assign to the workspace"`
	Storage     types.NullIDV7    `json:"storage,omitzero"      description:"Storage identifier to assign. When omitted or null, the instance default storage is used (or, while there is none, the first one created later). Immutable after creation."`
	NoStorage   bool              `json:"no_storage,omitempty"  description:"Create the workspace without a storage, even when the instance has a default one: it takes no file until one is assigned, once; not with storage"`
	Locale      repository.Locale `json:"locale,omitempty"      description:"Default language of the workspace, that of the accounts created when inviting people to it: a supported locale, e.g. fr_FR (default: en_US)"`
}

// GetDomainsInput lists the domains of the workspace.
type GetDomainsInput struct {
	workspace.AuthenticatedWorkspaceAdmin
}

// PostDomainInput adds a domain to the workspace.
type PostDomainInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Domain string `json:"domain" validate:"required,max=253" transform:"trimSpaces" description:"The domain name, e.g. example.com"`
}

// DomainInput acts on a domain of the workspace.
type DomainInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	DomainID types.IDV7 `path:"domain_id" description:"Identifier of the domain"`
}

// GetConnectionsInput lists the workspace's identity providers.
type GetConnectionsInput struct {
	workspace.AuthenticatedWorkspaceAdmin
}

// PostConnectionInput adds an identity provider to the workspace.
type PostConnectionInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Kind    string               `json:"kind"              validate:"required,oneof=oidc saml ldap" description:"The kind of identity provider: oidc (OpenID Connect), saml (SAML 2.0) or ldap (an LDAP directory)"`
	Name    string               `json:"name"              validate:"required,max=64"               description:"The name on the sign-in button"                                                                    transform:"trimSpaces"`
	Enabled bool                 `json:"enabled,omitempty"                                          description:"Whether members can sign in with it; needs the plan and the instance to allow it"`
	OIDC    *ConnectionOIDCInput `json:"oidc,omitempty"                                             description:"The OpenID Connect configuration, required for oidc"`
	SAML    *ConnectionSAMLInput `json:"saml,omitempty"                                             description:"The SAML configuration, required for saml"`
	LDAP    *ConnectionLDAPInput `json:"ldap,omitempty"                                             description:"The LDAP configuration, required for ldap"`
}

// PatchConnectionInput changes an identity provider of the workspace.
type PatchConnectionInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ConnectionID types.IDV7           `path:"connection_id" description:"Identifier of the identity provider"`
	Name         *string              `                     description:"The name on the sign-in button"                                                                 json:"name,omitempty"    validate:"omitempty,max=64"`
	Enabled      *bool                `                     description:"Whether members can sign in with it"                                                            json:"enabled,omitempty"`
	OIDC         *ConnectionOIDCInput `                     description:"The OpenID Connect configuration, replaced whole; an empty client_secret keeps the current one" json:"oidc,omitempty"`
	SAML         *ConnectionSAMLInput `                     description:"The SAML configuration, replaced whole"                                                         json:"saml,omitempty"`
	LDAP         *ConnectionLDAPInput `                     description:"The LDAP configuration, replaced whole; an empty bind_password keeps the current one"           json:"ldap,omitempty"`
}

// ConnectionOIDCInput is the configuration of an OpenID Connect identity
// provider.
type ConnectionOIDCInput struct {
	Issuer       string `json:"issuer"                  validate:"required,max=512" description:"The issuer URL, whose discovery document is at <issuer>/.well-known/openid-configuration" example:"https://login.microsoftonline.com/<tenant>/v2.0"`
	ClientID     string `json:"client_id"               validate:"required,max=512" description:"The client ID registered at the identity provider"`
	ClientSecret string `json:"client_secret,omitempty" validate:"max=2048"         description:"The client secret; required to create, empty to keep the current one"`
	EmailClaim   string `json:"email_claim,omitempty"   validate:"max=128"          description:"The ID token claim holding the email, email by default"`
}

// ConnectionSAMLInput is the configuration of a SAML identity provider:
// its metadata, at a URL or given whole.
type ConnectionSAMLInput struct {
	MetadataURL    string `json:"metadata_url,omitempty"    validate:"max=2048"   description:"The URL of the identity provider's metadata, read again every hour; or metadata_xml"                                     example:"https://login.microsoftonline.com/<tenant>/federationmetadata/2007-06/federationmetadata.xml?appid=<app>"`
	MetadataXML    string `json:"metadata_xml,omitempty"    validate:"max=262144" description:"The identity provider's metadata (XML); or metadata_url"`
	EmailAttribute string `json:"email_attribute,omitempty" validate:"max=256"    description:"The assertion attribute holding the email; empty looks for email, mail and the emailaddress claim, then an email NameID"`
}

// ConnectionLDAPInput is the configuration of an LDAP directory, reached
// over TLS only.
type ConnectionLDAPInput struct {
	URL            string `json:"url"                       validate:"required,max=512"  description:"The directory's URL: ldaps://host[:636], or ldap://host[:389] with start_tls"                                 example:"ldaps://dc1.example.com"`
	StartTLS       bool   `json:"start_tls,omitempty"                                    description:"Upgrade an ldap:// connection with StartTLS (required for ldap://)"`
	CACert         string `json:"ca_cert,omitempty"         validate:"max=65536"         description:"The PEM certificate of the private authority that signed the directory's certificate; the system's otherwise"`
	BindDN         string `json:"bind_dn"                   validate:"required,max=1024" description:"The DN of the service account that finds the users"                                                           example:"CN=busypeople,OU=Services,DC=example,DC=com"`
	BindPassword   string `json:"bind_password,omitempty"   validate:"max=1024"          description:"The service account's password; required to create, empty to keep the current one"`
	BaseDN         string `json:"base_dn"                   validate:"required,max=1024" description:"Where the users are searched"                                                                                 example:"OU=Staff,DC=example,DC=com"`
	UserFilter     string `json:"user_filter,omitempty"     validate:"max=1024"          description:"The filter finding a user, {email} replaced by the escaped email; (mail={email}) by default"                  example:"(&(objectClass=user)(userPrincipalName={email}))"`
	EmailAttribute string `json:"email_attribute,omitempty" validate:"max=64"            description:"The attribute holding a user's email, mail by default"`
}

// PostConnectionTestInput tests an LDAP identity provider of the
// workspace.
type PostConnectionTestInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ConnectionID types.IDV7 `path:"connection_id" description:"Identifier of the identity provider"`
	Email        string     `                     description:"An email to look up in the directory, without signing in" json:"email,omitempty" validate:"omitempty,email,max=320" transform:"lowercase,trimSpaces"`
}

// ConnectionInput acts on an identity provider of the workspace.
type ConnectionInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	ConnectionID types.IDV7 `path:"connection_id" description:"Identifier of the identity provider"`
}

// MemberInput is the input for workspace admins acting on a member:
// removing them, granting or revoking their admin rights.
type MemberInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// PostMemberInput is the input for workspace admins adding a member by
// email address: an existing account, or a new one invited to choose its
// password.
type PostMemberInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Email      string             `json:"email"                validate:"required,email,max=255" transform:"lowercase,trimSpaces" description:"Email address of the person to add"`
	Title      *string            `json:"title,omitzero"       validate:"omitempty,max=8"                                         description:"Workspace title (civility)"`
	FirstName  string             `json:"first_name"           validate:"required,max=128"       transform:"trimSpaces"           description:"Workspace first name"`
	MiddleName *string            `json:"middle_name,omitzero" validate:"omitempty,max=128"                                       description:"Workspace middle name"`
	LastName   string             `json:"last_name"            validate:"required,max=128"       transform:"trimSpaces"           description:"Workspace last name"`
	NickName   *string            `json:"nickname,omitzero"    validate:"omitempty,max=64"                                        description:"Workspace nickname"`
	Locale     *repository.Locale `json:"locale,omitzero"                                                                         description:"Language of a new account (default: the workspace's default language); ignored for an existing account"`
	Admin      bool               `json:"admin,omitzero"                                                                          description:"Make the member a workspace admin"`
	Position   *string            `json:"position,omitzero"    validate:"omitempty,max=100"                                       description:"Position in the workspace (up to 100 characters, on one line), for an existing account too"`
	Projects   []types.IDV7       `json:"projects,omitzero"    validate:"max=50"                                                  description:"Projects of the workspace, not archived, to add the member to (as a member)"`
	Groups     []types.IDV7       `json:"groups,omitzero"      validate:"max=50"                                                  description:"Groups of the workspace to add the member to"`
}

// PatchMemberInput is the input for workspace admins changing a member's
// workspace names and position. A field left out is unchanged; an empty
// string clears it, except first_name and last_name which cannot be
// cleared.
type PatchMemberInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	UserID     types.IDV7 `path:"user_id" description:"Identifier of the user"`
	Title      *string    `               description:"Workspace title (civility); empty clears it" json:"title,omitzero"       validate:"omitempty,max=8"`
	FirstName  *string    `               description:"Workspace first name; cannot be cleared"     json:"first_name,omitzero"  validate:"omitempty,max=128"`
	MiddleName *string    `               description:"Workspace middle name; empty clears it"      json:"middle_name,omitzero" validate:"omitempty,max=128"`
	LastName   *string    `               description:"Workspace last name; cannot be cleared"      json:"last_name,omitzero"   validate:"omitempty,max=128"`
	NickName   *string    `               description:"Workspace nickname; empty clears it"         json:"nickname,omitzero"    validate:"omitempty,max=64"`

	Position types.Patch[string] `description:"Position in the workspace (up to 100 characters, on one line); empty or null clears it" json:"position,omitzero" validate:"omitempty,max=100"`
}

// PatchMyMemberInput is the input for a member changing their own
// position in the session workspace.
type PatchMyMemberInput struct {
	workspace.AuthenticatedWorkspaceUser

	Position types.Patch[string] `description:"Position in the workspace (up to 100 characters, on one line); empty or null clears it" json:"position,omitzero" validate:"omitempty,max=100"`
}

// PutMyPictureInput is the input for a member setting their own profile
// picture. The image is the raw body, left undecoded.
type PutMyPictureInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// DeleteMyPictureInput is the input for a member removing their own
// profile picture.
type DeleteMyPictureInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PutMemberPictureInput is the input for a workspace admin setting a
// member's profile picture. The image is the raw body, left undecoded.
type PutMemberPictureInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// DeleteMemberPictureInput is the input for a workspace admin removing a
// member's profile picture.
type DeleteMemberPictureInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// GetEmojiInput is the input for listing the custom emoji of the session
// workspace.
type GetEmojiInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PutEmojiInput is the input for adding a custom emoji to the session
// workspace. The image is the raw body, left undecoded.
type PutEmojiInput struct {
	workspace.AuthenticatedWorkspaceUser

	Shortcode string `path:"shortcode" description:"Shortcode of the emoji, without colons: 2 to 32 lowercase letters, digits, _ or -"`
}

// DeleteEmojiInput is the input for deleting a custom emoji of the session
// workspace.
type DeleteEmojiInput struct {
	workspace.AuthenticatedWorkspaceUser

	Shortcode string `path:"shortcode" description:"Shortcode of the emoji, without colons"`
}

// GetMemberInput is the input for retrieving a single member of the
// session workspace by user id. Any active member of the workspace
// may call this — same visibility model as `GET /workspaces/members`.
//
// Path-param name `user_id` matches the existing PUT/DELETE on the
// same template so gorilla/mux registers a single shared template
// (different param names would create two separate templates and
// fragment the CORS preflight config).
type GetMemberInput struct {
	workspace.AuthenticatedWorkspaceUser

	UserID types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// GetMembersInput is the input for searching members of the session
// workspace. All filters are optional; combined with AND. Any active
// member of the workspace may run the search — see route auth.
//
// Project-scoped listings live at `GET /projects/{id}/members` (which
// also reports project-level admin flags); this route deliberately
// does not accept a `project` filter to avoid conflating workspace
// admin and project admin in the same response.
type GetMembersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Text              string         `query:"text"                 transform:"trimSpaces"           description:"Words, split on spaces, each found inside the first name, last name, email or nickname, anywhere in the field, ignoring case and accents (jerome finds Jérôme); at least 3 characters. Without order, members where a word starts a field, or a word within it, come first, then by name" validate:"omitempty,min=3"`
	Email             string         `query:"email"                transform:"lowercase,trimSpaces" description:"Exact email match"`
	Admin             bool           `query:"admin"                                                 description:"If true, only return workspace admins"`
	Order             string         `query:"order"                                                 description:"Sort order: name (last then first name, the default), joined (newest first) or admins_first (admins, then by name)"                                                                                                                                                                       validate:"omitempty,oneof=name joined admins_first"`
	NotInGroup        types.NullIDV7 `query:"not_in_group"                                          description:"Leaves out the members of this group"`
	NotInProject      types.NullIDV7 `query:"not_in_project"                                        description:"Leaves out the members of this project, its own and its group's"`
	NotInProjectGroup types.NullIDV7 `query:"not_in_project_group"                                  description:"Leaves out the members of this project group"`
	NotInChat         types.NullIDV7 `query:"not_in_chat"                                           description:"Leaves out the participants of this chat"`
	Kind              string         `query:"kind"                                                  description:"person keeps people only, bot integrations' bots only; both when left out. A bot's text search matches its handle, never an email"                                                                                                                                                        validate:"omitempty,oneof=person bot"`
	CanJoinCalls      bool           `query:"can_join_calls"                                        description:"If true, only return the bots that can be invited to calls now (bot.can_join_calls)"`
	Exclude           []types.IDV7   `query:"exclude"                                               description:"Leaves out these users (repeat the param: ?exclude=a&exclude=b), up to 100"                                                                                                                                                                                                               validate:"max=100"`
}

// GetMembersBatchInput is the input for the batch-by-id member lookup.
// Same visibility as `GET /workspaces/members/{user_id}` (any active
// workspace member); response shape is the same list output as
// `GET /workspaces/members` but the list is bounded by the input slice
// rather than by pagination.
//
// `user_id` is repeated in the query string
// (`?user_id=a&user_id=b...`). Unknown / inactive ids simply don't
// appear in the response — callers diff against the input list if
// they need to surface missing users. Capped at 50 to keep the SQL
// `ANY(UUID[])` plan predictable and the URL length sane; bump if a
// real caller needs more.
type GetMembersBatchInput struct {
	workspace.AuthenticatedWorkspaceUser

	UserIDs []types.IDV7 `query:"user_id" description:"User ids to look up (repeat the param)" validate:"min=1,max=50"`
}

// AdminMemberInput is the input for instance admins managing workspace
// members. `FirstName` / `LastName` mirror [MemberInput] — mandatory
// on the PUT side, ignored on DELETE.
type AdminMemberInput struct {
	auth.AuthenticatedInstanceAdmin

	WorkspaceID types.IDV7 `path:"id"      description:"Identifier of the workspace"`
	UserID      types.IDV7 `path:"user_id" description:"Identifier of the user"`
	FirstName   string     `               description:"Workspace-scoped first name for the member (mandatory on PUT)" json:"first_name,omitempty" validate:"max=128"`
	LastName    string     `               description:"Workspace-scoped last name for the member (mandatory on PUT)"  json:"last_name,omitempty"  validate:"max=128"`
}

// AdminInvitationInput is the input for instance admins resending the
// invitation of a member of any workspace.
type AdminInvitationInput struct {
	auth.AuthenticatedInstanceAdmin

	WorkspaceID types.IDV7 `path:"id"      description:"Identifier of the workspace"`
	UserID      types.IDV7 `path:"user_id" description:"Identifier of the user"`
}

// PatchInput is the input for workspace admins changing the name and
// description of their workspace. A field left out (or null) is
// unchanged; the description is cleared with an empty string. The slug,
// part of the workspace's URL, is for instance admins only.
type PatchInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Name        *string `json:"name,omitzero"        validate:"omitempty,max=64" description:"New workspace name; cannot be blank"`
	Description *string `json:"description,omitzero"                             description:"New workspace description; an empty string clears it"`
}

// PatchIDInput is the input for updating an existing workspace.
type PatchIDInput struct {
	auth.AuthenticatedInstanceAdmin

	ID          types.IDV7        `path:"id" description:"Identifier of the workspace to update"`
	Name        string            `          description:"New workspace name"                                                                                                             json:"name,omitempty"        validate:"max=64"`
	Slug        string            `          description:"New workspace slug"                                                                                                             json:"slug,omitempty"        validate:"max=128"`
	Description *string           `          description:"New workspace description; an empty string clears it"                                                                           json:"description,omitempty"`
	Plan        types.NullIDV7    `          description:"Plan identifier to assign"                                                                                                      json:"plan,omitzero"`
	RemovePlan  bool              `          description:"Remove the assigned plan"                                                                                                       json:"remove_plan,omitzero"`
	Storage     types.NullIDV7    `          description:"Storage identifier to assign. Allowed only when the workspace currently has no storage; sticky once set."                       json:"storage,omitzero"`
	State       string            `          description:"New state: active (everything allowed), read_only (members only read) or locked (members only leave with their data)"           json:"state,omitempty"       validate:"omitempty,oneof=active read_only locked"`
	Locale      repository.Locale `          description:"New default language of the workspace, that of the accounts created when inviting people to it: a supported locale, e.g. fr_FR" json:"locale,omitempty"`
}

// AdminWorkspaceInput names a workspace an instance admin deletes or
// restores.
type AdminWorkspaceInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the workspace"`
}

// GetSettingsInput lists the settings of the session workspace. Any member
// reads them: they include limits the clients enforce too.
type GetSettingsInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// PatchSettingsInput changes settings of the session workspace. Workspace
// admins only.
type PatchSettingsInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Settings map[string]*string `description:"Settings to change, by key: the new value as a string, or null to reset it to its default" json:"settings" validate:"required,min=1,max=50"`
	DryRun   bool               `description:"Check the changes and return the settings as they would be, without saving them"                                                            query:"dry_run"`
}

// GetWorkHoursInput reads the working hours of the session workspace. Any
// member reads them.
type GetWorkHoursInput struct {
	workspace.AuthenticatedWorkspaceUser
}

// WorkRange is a working range of a day, in local time of the workspace.
type WorkRange struct {
	Start string `json:"start" validate:"required,len=5" description:"Start, HH:MM"                    example:"08:00"`
	End   string `json:"end"   validate:"required,len=5" description:"End, HH:MM (24:00 for midnight)" example:"12:00"`
}

// PutWorkHoursInput sets the working hours of the session workspace.
// Workspace admins only.
type PutWorkHoursInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Schedule map[string][]WorkRange `json:"schedule" validate:"required,max=7,dive,max=6,dive" description:"Working ranges by week day (monday ... sunday); a day left out or empty is not worked"`
	Exempt   []types.IDV7           `json:"exempt"   validate:"max=500"                        description:"Members the restrictions outside working hours do not apply to"`
}

// GetPlanInput is the input for reading what the workspace's plan allows
// and what the workspace uses of it.
type GetPlanInput struct {
	workspace.AuthenticatedWorkspaceAdmin
}

// GetGroupsInput lists the groups of the session workspace. Any member
// reads them, to grant access or mention them.
type GetGroupsInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Text string `query:"text" transform:"trimSpaces" description:"Partial, case-insensitive match on the group name"`
}

// GroupInput names a group of the session workspace, for any member.
type GroupInput struct {
	workspace.AuthenticatedWorkspaceUser

	GroupID types.IDV7 `path:"group_id" description:"Identifier of the group"`
}

// GroupMembersInput lists the members of a group.
type GroupMembersInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	GroupID types.IDV7 `path:"group_id" description:"Identifier of the group"`
}

// PostGroupInput creates a group. Workspace admins only.
type PostGroupInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	Name        string       `json:"name"                 validate:"required,max=128"   transform:"trimSpaces" description:"Group name, unique in the workspace whatever its case"`
	Description *string      `json:"description,omitzero" validate:"omitempty,max=1024"                        description:"Group description"`
	Members     []types.IDV7 `json:"members,omitempty"    validate:"max=500"                                   description:"Active members of the workspace to add"`
}

// PatchGroupInput changes a group. Workspace admins only.
type PatchGroupInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	GroupID     types.IDV7 `path:"group_id" description:"Identifier of the group"`
	Name        *string    `                description:"New group name"                             json:"name,omitzero"        validate:"omitempty,max=128"`
	Description *string    `                description:"New description; an empty string clears it" json:"description,omitzero" validate:"omitempty,max=1024"`
}

// AdminGroupInput names a group, for workspace admins.
type AdminGroupInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	GroupID types.IDV7 `path:"group_id" description:"Identifier of the group"`
}

// PostGroupMembersInput adds members to a group. Workspace admins only.
type PostGroupMembersInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	GroupID types.IDV7   `path:"group_id" description:"Identifier of the group"`
	Users   []types.IDV7 `                description:"Active members of the workspace to add; those already in the group are skipped" json:"users" validate:"required,min=1,max=500"`
}

// GroupMemberInput removes a member from a group. Workspace admins only.
type GroupMemberInput struct {
	workspace.AuthenticatedWorkspaceAdmin

	GroupID types.IDV7 `path:"group_id" description:"Identifier of the group"`
	UserID  types.IDV7 `path:"user_id"  description:"Identifier of the user"`
}

// GetPrincipalsInput searches what access can be granted to.
type GetPrincipalsInput struct {
	workspace.AuthenticatedWorkspaceUser

	Query string `description:"Partial, case-insensitive match on names; empty for the first of each kind" query:"q"     transform:"trimSpaces"`
	Limit int32  `description:"How many of each kind, up to 50 (10 by default)"                            query:"limit"                        validate:"min=0,max=50"`
}

// GetActivityInput lists what changed in the session workspace.
type GetActivityInput struct {
	workspace.AuthenticatedWorkspaceUser
	route.PaginationInput

	Since *time.Time `query:"since" description:"Only the events after this moment (RFC 3339)"`
}

// MemberDataInput is the input for a member erasing their own data from
// the session workspace.
type MemberDataInput struct {
	workspace.AuthenticatedWorkspaceUser

	Confirm string `json:"confirm" validate:"required,max=255" transform:"trimSpaces" description:"The workspace's slug, typed by the member to confirm"`
}

// AdminMemberDataInput is the input for an instance admin erasing a
// member's data from a workspace.
type AdminMemberDataInput struct {
	auth.AuthenticatedInstanceAdmin

	WorkspaceID types.IDV7 `path:"id"      description:"Identifier of the workspace"`
	UserID      types.IDV7 `path:"user_id" description:"Identifier of the member"`
}
