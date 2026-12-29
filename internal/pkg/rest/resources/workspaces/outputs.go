package workspaces

import (
	"context"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/numbers"
	"busypeople.tech/server/pkg/types"
)

// WorkspaceOutput is the REST response representation of a workspace.
type WorkspaceOutput struct {
	ID          types.IDV7     `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Slug        string         `json:"slug"`
	URL         string         `json:"url"`
	Plan        types.NullIDV7 `json:"plan,omitzero"        description:"Assigned plan identifier"`
	Storage     types.NullIDV7 `json:"storage,omitzero"     description:"Assigned storage identifier (set at creation or via the late-assignment PATCH; sticky once set)"`
	DeletedAt   *time.Time     `json:"deleted_at,omitempty" description:"When the workspace was deleted: only instance admins' listing shows deleted workspaces, until their purge"`
	State       string         `json:"state"                description:"What members may do: active (everything), read_only (only read) or locked (only leave with their data)"                                                                             validate:"required"`
	Managed     bool           `json:"managed"              description:"Whether the SaaS that sells this instance manages the workspace: instance admins cannot change, delete nor restore it"`
	Locale      string         `json:"locale,omitempty"     description:"Default language of the workspace, that of the accounts created when inviting people to it; only in the answers instance admins get when listing, creating and updating workspaces"                     example:"fr_FR"`
}

// WorkspaceBySlugOutput is a workspace found by its slug, with how to sign
// in to it, for its login page.
type WorkspaceBySlugOutput struct {
	WorkspaceOutput

	SignIn SignInOutput `json:"sign_in" description:"How to sign in to the workspace" validate:"required"`
}

// SignInOutput lists the sign-in methods a workspace offers, in display
// order.
type SignInOutput struct {
	Password    bool                     `json:"password"    description:"Whether members sign in with their email and password"`
	Providers   []SignInProviderOutput   `json:"providers"   description:"Social sign-in providers the workspace allows"             validate:"required"`
	Connections []SignInConnectionOutput `json:"connections" description:"The workspace's own identity providers (OIDC, SAML, LDAP)" validate:"required"`
}

// SignInProviderOutput is a social sign-in provider.
type SignInProviderOutput struct {
	ID       string `json:"id"        description:"Provider identifier"               example:"google" validate:"required"`
	Name     string `json:"name"      description:"Provider name, for the button"     example:"Google" validate:"required"`
	StartURL string `json:"start_url" description:"Where the browser goes to sign in"                  validate:"required"`
}

// SignInConnectionOutput is an identity provider of the workspace.
type SignInConnectionOutput struct {
	ID       string `json:"id"                  description:"Connection identifier"                                                           validate:"required"`
	Kind     string `json:"kind"                description:"oidc, saml or ldap"                                                              validate:"required" example:"oidc"`
	Name     string `json:"name"                description:"Name shown on the sign-in button"                                                validate:"required"`
	StartURL string `json:"start_url,omitempty" description:"Where the browser goes to sign in; absent for LDAP, which uses the sign-in form"`
}

// WorkspacesOutput represents a paginated list of workspaces in REST responses.
//
//nolint:revive // Name convention for resources
type WorkspacesOutput struct {
	List []WorkspaceOutput `json:"list" description:"List of workspaces" validate:"required"`
}

// Account states of a member, about their instance account.
const (
	// AccountActive is an account that can sign in.
	AccountActive = "active"
	// AccountPending is an account invited that never set a password.
	AccountPending = "pending"
	// AccountDisabled is an account an instance admin disabled.
	AccountDisabled = "disabled"
)

const (
	// KindPerson is a member who is a person.
	KindPerson = "person"
	// KindBot is an integration's bot.
	KindBot = "bot"
)

// WorkspaceMemberOutput is a member of the workspace. Effective name
// fields are already resolved at the SQL layer (workspace-specific
// overrides instance-level); empty strings indicate the user has no value
// for that field.
type WorkspaceMemberOutput struct {
	UserID     types.IDV7           `json:"user_id"`
	Kind       string               `json:"kind"                  description:"person, or bot: an integration's bot, its bot block telling which"                                                                   validate:"required,oneof=person bot"`
	Email      string               `json:"email"                 description:"The member's email; empty for a bot"`
	IsAdmin    bool                 `json:"is_admin"              description:"User is workspace administrator"`
	Since      time.Time            `json:"since"                 description:"Date the user joined the workspace"`
	Title      string               `json:"title,omitempty"       description:"Title (civility)"`
	FirstName  string               `json:"first_name,omitempty"`
	MiddleName string               `json:"middle_name,omitempty"`
	LastName   string               `json:"last_name,omitempty"`
	Nickname   string               `json:"nickname,omitempty"`
	Account    string               `json:"account"               description:"Instance account: active, pending (invited, never set a password) or disabled (by an instance admin, cannot sign in)"                validate:"required,oneof=active pending disabled"`
	Removed    bool                 `json:"removed"               description:"The user was removed from the workspace (only single and batch reads return them): show them as a deleted user"`
	TimeZone   *string              `json:"time_zone"             description:"The member's profile time zone (IANA name, such as Europe/Paris), the one their session gets; null when they never set one"`
	Position   *string              `json:"position"              description:"The member's position in the workspace (\"Designer\"), null without one"`
	Picture    *MemberPictureOutput `json:"picture"               description:"The member's profile picture in the workspace, null without one or when the workspace does not use them (workspace.member_pictures)"`
	Bot        *MemberBotOutput     `json:"bot,omitempty"         description:"Only for a bot: the integration behind it"`

	EffectiveLocale   string `json:"effective_locale,omitempty"    description:"Only for an integration's token: the language to write to the member in, theirs, else the workspace's default (workspace.default_locale), else en_US"`
	EffectiveTimeZone string `json:"effective_time_zone,omitempty" description:"Only for an integration's token: the time zone (IANA name) that applies to the member, theirs, else the workspace's (workspace.time_zone), else UTC"`
}

// MemberBotOutput is the integration behind a bot member.
type MemberBotOutput struct {
	Integration         types.IDV7                `json:"integration"            validate:"required" description:"Identifier of the integration"`
	Handle              string                    `json:"handle"                 validate:"required" description:"How people mention the bot, without the @"`
	Summary             string                    `json:"summary"                                    description:"A one-line tagline of the integration, in the request's locale, else in English; empty without one"`
	Description         string                    `json:"description"                                description:"What the integration does, from its manifest, in the request's locale, else in English"`
	HomepageURL         string                    `json:"homepage_url"                               description:"The integration's site, empty without one"`
	DocumentationURL    string                    `json:"documentation_url"                          description:"How to use the integration, empty without one"`
	TermsURL            string                    `json:"terms_url"                                  description:"The integration's terms of service, empty for one added before manifests had to name them"`
	PrivacyURL          string                    `json:"privacy_url"                                description:"The integration's privacy policy, empty for one added before manifests had to name it"`
	Publisher           *MemberBotPublisherOutput `json:"publisher"                                  description:"Who publishes the integration; null for one added before manifests had to name one"`
	Support             *MemberBotSupportOutput   `json:"support"                                    description:"Where to get help with the integration; null for one added before manifests had to name one"`
	LogoURL             *string                   `json:"logo_url"                                   description:"The integration's logo, the bot's picture; null without one"`
	AddedBy             *types.IDV7               `json:"added_by"                                   description:"The admin who added it, null when their account is gone"`
	AddedAt             time.Time                 `json:"added_at"               validate:"required"`
	Removed             bool                      `json:"removed"                                    description:"Its admins removed the integration: show the bot as removed"`
	CanMessage          bool                      `json:"can_message"                                description:"Members can write to the bot: it is active, integrations are on and it may post (chats:write)"`
	Mentionable         bool                      `json:"mentionable"                                description:"Mentioning the bot asks it something: it is active, integrations are on and it hears bot.mentioned. Mention suggestions offer these bots only"`
	DirectChatsReadOnly bool                      `json:"direct_chats_read_only"                     description:"The bot only sends messages: in a direct chat with it, members read and react, and cannot write"`
	CanJoinCalls        bool                      `json:"can_join_calls"                             description:"The bot can be invited to calls, and to events with one: it is active, integrations are on and it hears call.invited (calls:read)"`
}

// MemberBotPublisherOutput is who publishes the integration behind a bot.
type MemberBotPublisherOutput struct {
	Name string `json:"name"          validate:"required"`
	URL  string `json:"url,omitempty"`
}

// MemberBotSupportOutput is where to get help with the integration behind
// a bot: a URL, an email address or both.
type MemberBotSupportOutput struct {
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// EmojiOutput is a custom emoji of the workspace.
type EmojiOutput struct {
	ID        types.IDV7  `json:"id"         validate:"required" description:"Identifier of the emoji"`
	Shortcode string      `json:"shortcode"  validate:"required" description:"Shortcode of the emoji, without colons: written :shortcode:"`
	File      types.IDV7  `json:"file"       validate:"required" description:"The emoji's image: GET /files/{id}/content, 128 pixels at most, square"`
	CreatedBy *types.IDV7 `json:"created_by"                     description:"Who added it, null once they are gone"`
	CreatedAt time.Time   `json:"created_at" validate:"required" description:"When it was added"`
}

// EmojiListOutput is the custom emoji of the workspace.
type EmojiListOutput struct {
	List []*EmojiOutput `json:"list" validate:"required" description:"The custom emoji, by shortcode"`
}

// NewEmojiOutput is the output of a custom emoji.
func NewEmojiOutput(e customemoji.Emoji) *EmojiOutput {
	out := &EmojiOutput{ID: e.ID, Shortcode: e.Shortcode, File: e.File, CreatedAt: e.CreatedAt}
	if e.CreatedBy.Valid {
		out.CreatedBy = new(e.CreatedBy.IDV7)
	}
	return out
}

// MemberPictureOutput is a member's profile picture.
type MemberPictureOutput struct {
	ID    types.IDV7 `json:"id"    validate:"required" description:"The picture's file: GET /files/{id}/content (512 pixels at most) or GET /files/{id}/variants/avatar/{width} (64, 128 or 256)"`
	Color string     `json:"color" validate:"required" description:"The picture's dominant color (#rrggbb), to show while it loads"`
}

// NewMemberPictureOutput is a member's picture, nil without one.
func NewMemberPictureOutput(p *workspaces.MemberPicture) *MemberPictureOutput {
	if p == nil {
		return nil
	}
	return &MemberPictureOutput{ID: p.File, Color: p.Color}
}

// WorkspaceMembersOutput is a paginated list of workspace members.
type WorkspaceMembersOutput struct {
	List []WorkspaceMemberOutput `json:"list" description:"List of workspace members" validate:"required"`
}

// PostMemberOutput is the member added, with the link to give them when
// the instance cannot send mails.
type PostMemberOutput struct {
	WorkspaceMemberOutput

	ActivationLink string                `json:"activation_link,omitempty" description:"Only when the instance has mailing disabled and the member has no password yet: the link to give them to choose their password"`
	Projects       []JoinedProjectOutput `json:"projects"                  description:"The projects the member was added to"                                                                                           validate:"required"`
	Groups         []JoinedGroupOutput   `json:"groups"                    description:"The groups the member was added to"                                                                                             validate:"required"`
}

// JoinedProjectOutput is a project a member was added to.
type JoinedProjectOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Slug string     `json:"slug" validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// JoinedGroupOutput is a group a member was added to.
type JoinedGroupOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// InvitationOutput is the result of resending an invitation.
type InvitationOutput struct {
	ActivationLink string `json:"activation_link,omitempty" description:"Only when the instance has mailing disabled (no mail is sent then): the link to give the member to choose their password"`
}

// NewWorkspaceMemberOutput is the summary of a workspace member, as the
// member routes give it.
func NewWorkspaceMemberOutput(m workspaces.WorkspaceMember) WorkspaceMemberOutput {
	kind, account := KindPerson, AccountActive
	switch {
	case m.Bot:
		kind = KindBot
	case !m.HasPassword:
		account = AccountPending
	case !m.Active:
		account = AccountDisabled
	}
	email := m.Email
	if m.Bot {
		// A bot's address is made up (.invalid): nobody writes to it.
		email = ""
	}
	return WorkspaceMemberOutput{
		UserID:     m.UserID,
		Kind:       kind,
		Email:      email,
		IsAdmin:    m.IsAdmin,
		Since:      m.Since,
		Title:      m.Title,
		FirstName:  m.FirstName,
		MiddleName: m.MiddleName,
		LastName:   m.LastName,
		Nickname:   m.Nickname,
		Account:    account,
		Removed:    m.Removed,
		TimeZone:   m.TimeZone,
		Position:   m.Position,
		Picture:    NewMemberPictureOutput(m.Picture),
	}
}

// DomainOutput is a domain of the workspace.
type DomainOutput struct {
	ID            types.IDV7 `json:"id"              validate:"required"`
	Domain        string     `json:"domain"          validate:"required" description:"The domain name, lowercase, IDN as punycode"                                                   example:"example.com"`
	Status        string     `json:"status"          validate:"required" description:"pending (record not found yet), verified, or suspended (the last daily check did not find it)" example:"verified"`
	RecordName    string     `json:"record_name"     validate:"required" description:"Name of the TXT record to add to the DNS"                                                      example:"_busypeople-verification.example.com"`
	RecordValue   string     `json:"record_value"    validate:"required" description:"Value of the TXT record"`
	Created       time.Time  `json:"created"         validate:"required"`
	VerifiedAt    *time.Time `json:"verified_at"                         description:"When the domain was verified"`
	LastCheckedAt *time.Time `json:"last_checked_at"                     description:"When its record was last checked"`
	SuspendedAt   *time.Time `json:"suspended_at"                        description:"When a check last failed to find its record"`
}

// DomainsOutput lists the domains of the workspace.
type DomainsOutput struct {
	List []DomainOutput `json:"list" validate:"required"`
}

// ConnectionOutput is an identity provider of the workspace. Its secrets
// never come back.
type ConnectionOutput struct {
	ID                types.IDV7            `json:"id"                 validate:"required"`
	Kind              string                `json:"kind"               validate:"required" description:"oidc, saml or ldap"                                                                                                        example:"oidc"`
	Name              string                `json:"name"               validate:"required" description:"The name on the sign-in button"`
	Enabled           bool                  `json:"enabled"                                description:"Whether its switch is on"`
	Available         bool                  `json:"available"                              description:"Whether the plan and the instance allow it: members sign in with it when it is on and available"`
	UnavailableReason *string               `json:"unavailable_reason"                     description:"Why it is not available: plan (not in the workspace's plan) or instance (turned off on the instance)"                      example:"plan"`
	CallbackURL       string                `json:"callback_url"                           description:"The redirect URL to register at the identity provider; for SAML, the assertion consumer service (ACS) URL; empty for LDAP"`
	OIDC              *ConnectionOIDCOutput `json:"oidc"                                   description:"Its OpenID Connect configuration"`
	SAML              *ConnectionSAMLOutput `json:"saml"                                   description:"Its SAML configuration"`
	LDAP              *ConnectionLDAPOutput `json:"ldap"                                   description:"Its LDAP configuration"`
	Created           time.Time             `json:"created"            validate:"required"`
	Updated           time.Time             `json:"updated"            validate:"required"`
}

// ConnectionOIDCOutput is the OpenID Connect configuration of an identity
// provider, without its secret.
type ConnectionOIDCOutput struct {
	Issuer          string `json:"issuer"            validate:"required"`
	ClientID        string `json:"client_id"         validate:"required"`
	HasClientSecret bool   `json:"has_client_secret"                     description:"Whether a client secret is set"`
	EmailClaim      string `json:"email_claim"       validate:"required" description:"The ID token claim holding the email"`
}

// ConnectionSAMLOutput is the SAML configuration of an identity provider,
// and what to register there.
type ConnectionSAMLOutput struct {
	MetadataURL    *string `json:"metadata_url"     description:"The URL of the identity provider's metadata, when set"`
	HasMetadataXML bool    `json:"has_metadata_xml" description:"Whether the identity provider's metadata was given whole"`
	EmailAttribute *string `json:"email_attribute"  description:"The assertion attribute holding the email, when set"`
	EntityID       string  `json:"entity_id"        description:"The entity ID (audience) to register at the identity provider"                   validate:"required"`
	SPMetadataURL  string  `json:"sp_metadata_url"  description:"Where this connection's metadata is served, for the identity provider to import" validate:"required"`
}

// ConnectionLDAPOutput is the LDAP configuration of an identity provider,
// without the service account's password.
type ConnectionLDAPOutput struct {
	URL             string `json:"url"               validate:"required"`
	StartTLS        bool   `json:"start_tls"`
	HasCACert       bool   `json:"has_ca_cert"                           description:"Whether a private authority's certificate is set"`
	BindDN          string `json:"bind_dn"           validate:"required"`
	HasBindPassword bool   `json:"has_bind_password"                     description:"Whether the service account's password is set"`
	BaseDN          string `json:"base_dn"           validate:"required"`
	UserFilter      string `json:"user_filter"       validate:"required" description:"The filter finding a user, {email} replaced by the escaped email"`
	EmailAttribute  string `json:"email_attribute"   validate:"required" description:"The attribute holding a user's email"`
}

// ConnectionTestOutput is the outcome of a test of an LDAP identity
// provider.
type ConnectionTestOutput struct {
	OK    bool                      `json:"ok"    description:"Whether the directory answered, and found the user of email when given"`
	Error *string                   `json:"error" description:"Why not: unreachable (the directory could not be reached over TLS), bind (it refused the service account), base_dn (it has no such base DN) or user_not_found (no user, or several, has the email)" example:"unreachable"`
	User  *ConnectionTestUserOutput `json:"user"  description:"The user of email, when found"`
}

// ConnectionTestUserOutput is the user of an email in a directory.
type ConnectionTestUserOutput struct {
	DN    string `json:"dn"    validate:"required"`
	ID    string `json:"id"    validate:"required" description:"The user's stable identifier: objectGUID, entryUUID, nsUniqueId, ipaUniqueID, or the DN"`
	Email string `json:"email"                     description:"The email the directory holds"`
}

// ConnectionsOutput lists the identity providers of the workspace.
type ConnectionsOutput struct {
	List []ConnectionOutput `json:"list" validate:"required"`
}

func (r *Resources) getWorkspaceOutput(ctx context.Context, ws workspaces.Workspace) WorkspaceOutput {
	url, err := ws.URL(ctx)
	if err != nil {
		r.logger.Warn("failed to generate workspace url", zap.Error(err))
	}
	return WorkspaceOutput{
		ID:          ws.ID(),
		Name:        ws.Name(),
		Description: ws.Description(),
		Slug:        ws.Slug(),
		URL:         url,
		Plan:        ws.Plan(),
		Storage:     ws.Storage(),
		DeletedAt:   ws.DeletedAt(),
		State:       string(ws.State()),
		Managed:     ws.ExternalID() != nil,
	}
}

// getAdminWorkspaceOutput is a workspace as instance admins get it, with
// its default language. That one is left out when it cannot be read: a
// workspace created or changed is not reported as a failure.
func (r *Resources) getAdminWorkspaceOutput(ctx context.Context, ws workspaces.Workspace) WorkspaceOutput {
	out := r.getWorkspaceOutput(ctx, ws)
	code, err := r.wsSettings.String(ctx, ws.ID(), workspacesettings.DefaultLocale)
	if err != nil {
		r.logger.Warn("failed to read the workspace's default language", zap.Error(err))
		return out
	}
	out.Locale = code
	return out
}

// WorkspaceSettingOutput is one setting of a workspace.
type WorkspaceSettingOutput struct {
	Key               string                        `json:"key"                          description:"Setting key"                                                                                                                                                                                 example:"chats.group.max_members" validate:"required"`
	Kind              string                        `json:"kind"                         description:"Value type"                                                                                                                                                                                  example:"int"                     validate:"required,oneof=int bool string"`
	Title             string                        `json:"title"                        description:"Short setting title"                                                                                                                                                                                                           validate:"required"`
	Description       string                        `json:"description,omitempty"        description:"Setting description"`
	Value             string                        `json:"value"                        description:"Effective value as a string"                                                                                                                                                                 example:"10"                      validate:"required"`
	Default           string                        `json:"default"                      description:"Default value as a string"                                                                                                                                                                   example:"10"                      validate:"required"`
	Min               *int64                        `json:"min,omitempty"                description:"Minimum value of an int setting"`
	Max               *int64                        `json:"max,omitempty"                description:"Maximum value of an int setting: the instance's, or the setting's own"`
	Step              *int64                        `json:"step,omitempty"               description:"An int setting's values are multiples of it"`
	Customized        bool                          `json:"customized"                   description:"Whether the workspace changed the default value"`
	UpdatedAt         *time.Time                    `json:"updated_at,omitempty"         description:"When the setting was last changed"`
	UpdatedBy         *types.IDV7                   `json:"updated_by,omitempty"         description:"Who last changed the setting"`
	Available         bool                          `json:"available"                    description:"Whether the setting can be on: false when the workspace's plan does not include its feature, or the instance turned off what it depends on; it then reads as off (its stored value is kept)"`
	UnavailableReason string                        `json:"unavailable_reason,omitempty" description:"Why the setting is not available: plan (the workspace's plan) or instance (turned off on the instance)"                                                                                      example:"plan"`
	Category          string                        `json:"category"                     description:"Key of the setting's category (see categories)"                                                                                                                                                                                validate:"required"`
	Feature           string                        `json:"feature,omitempty"            description:"Plan feature that gates the setting (see GET /workspaces/plan)"`
	PlanMax           *uint64                       `json:"plan_max,omitempty"           description:"Maximum value of an int setting set by the workspace's plan (max is already the lower of this and the instance's)"`
	Format            string                        `json:"format,omitempty"             description:"How to edit a string setting's value: domains (domain names separated by commas), timezone (an IANA time zone, such as Europe/Paris); absent for plain text"                                 example:"domains"`
	Values            []WorkspaceSettingValueOutput `json:"values,omitempty"             description:"The only values a string setting takes, with their labels; absent when it takes any"`
	// ExcludedMembers is set on auth.allowed_email_domains for admins.
	ExcludedMembers *int64 `json:"excluded_members,omitempty" description:"On auth.allowed_email_domains, for workspace admins: how many active members (bots left out) have an email outside the domains, and can no longer sign in"`
}

// WorkspaceSettingValueOutput is one of the values a string setting takes.
type WorkspaceSettingValueOutput struct {
	Value string `json:"value"           description:"The value"                                                              example:"fr_FR"             validate:"required"`
	Label string `json:"label,omitempty" description:"Translated label of the value; absent when the value speaks for itself" example:"Français (France)"`
}

// WorkspaceSettingsOutput lists the settings of a workspace.
type WorkspaceSettingsOutput struct {
	List            []WorkspaceSettingOutput `json:"list"                       description:"Settings of the workspace"                                                                                                                             validate:"required"`
	Categories      []SettingCategoryOutput  `json:"categories"                 description:"Categories of the settings listed, in display order"                                                                                                   validate:"required"`
	InstanceContact string                   `json:"instance_contact,omitempty" description:"How to reach the instance administrators (an email address, a phone number...), free text; only for workspace admins, and when the instance gives one"`
}

// SettingCategoryOutput is a category of workspace settings.
type SettingCategoryOutput struct {
	Key         string `json:"key"                   description:"Category key, the start of its settings' keys" validate:"required"`
	Title       string `json:"title"                 description:"Translated title"                              validate:"required"`
	Description string `json:"description,omitempty" description:"Translated description"`
}

func getWorkspaceSettingsOutput(list []workspacesettings.Setting, loc i18n.Locale) WorkspaceSettingsOutput {
	out := WorkspaceSettingsOutput{
		List:       make([]WorkspaceSettingOutput, 0, len(list)),
		Categories: []SettingCategoryOutput{},
	}
	used := map[string]bool{}
	for _, s := range list {
		used[s.Category] = true
	}
	for _, c := range workspacesettings.Categories() {
		if !used[c.Key] {
			continue
		}
		description := c.Description
		if description != "" {
			description = loc.GetC(settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT, description)
		}
		out.Categories = append(out.Categories, SettingCategoryOutput{
			Key:         c.Key,
			Title:       loc.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, c.Title),
			Description: description,
		})
	}
	for _, s := range list {
		description := s.Description
		if description != "" {
			description = loc.GetC(settings.SETTING_DESCRIPTION_CONTEXT, description)
		}
		out.List = append(out.List, WorkspaceSettingOutput{
			Key:               string(s.Key),
			Kind:              string(s.Kind),
			Title:             loc.GetC(settings.SETTING_TITLE_CONTEXT, s.Title),
			Description:       description,
			Value:             s.Value,
			Default:           s.Default,
			Min:               s.Min,
			Max:               s.Max,
			Step:              s.Step,
			Customized:        s.Customized,
			UpdatedAt:         s.UpdatedAt,
			UpdatedBy:         s.UpdatedBy,
			Available:         s.Available,
			UnavailableReason: s.UnavailableReason,
			Category:          s.Category,
			Feature:           string(s.Feature),
			PlanMax:           numbers.UnsignedPTR[uint64](s.PlanMax),
			Format:            s.Format,
			Values:            workspaceSettingValuesOutput(s.Values, loc),
		})
	}
	return out
}

// WorkHoursOutput are the working hours of a workspace, and what it
// refuses outside of them.
type WorkHoursOutput struct {
	TimeZone     string                 `json:"time_zone"    validate:"required" description:"IANA time zone of the working hours (workspace setting workspace.time_zone)"`
	Schedule     map[string][]WorkRange `json:"schedule"     validate:"required" description:"Working ranges by week day, every day present"`
	Restrictions WorkRestrictionsOutput `json:"restrictions"                     description:"What is refused outside working hours (workspace settings workhours.restrict_*)"`
	Exempt       []types.IDV7           `json:"exempt"       validate:"required" description:"Members the restrictions do not apply to"`
}

// WorkRestrictionsOutput tells what a workspace refuses outside working
// hours.
type WorkRestrictionsOutput struct {
	Calendar bool `json:"calendar" description:"Calendar events (but all-day ones and those over several days)"`
	Calls    bool `json:"calls"    description:"Starting or joining calls"`
	Chat     bool `json:"chat"     description:"Writing in chats"`
}

// WorkspacePlanOutput is what the workspace's plan allows, and what the
// workspace uses of it.
type WorkspacePlanOutput struct {
	Plan     *PlanInfoOutput          `json:"plan"     description:"The workspace's plan; null without one: every feature is included and nothing is limited"`
	Features []PlanFeatureOutput      `json:"features" description:"Every feature a plan can include, and whether the workspace's does"                       validate:"required"`
	Limits   []PlanSettingLimitOutput `json:"limits"   description:"Limits the plan can set on workspace settings, and the workspace's"                       validate:"required"`
	Quotas   []PlanQuotaOutput        `json:"quotas"   description:"Usage quotas of the plan, with what the workspace uses"                                   validate:"required"`
}

// PlanInfoOutput names the workspace's plan.
type PlanInfoOutput struct {
	Name        string  `json:"name"        description:"Plan name"                        validate:"required"`
	Description *string `json:"description" description:"Plan description, null when none"`
}

// PlanFeatureOutput is a feature a plan can include.
type PlanFeatureOutput struct {
	Key         string `json:"key"                   description:"Feature key, as settings name it in feature"                      validate:"required"`
	Title       string `json:"title"                 description:"Translated title"                                                 validate:"required"`
	Description string `json:"description,omitempty" description:"Translated description"`
	Included    bool   `json:"included"              description:"Whether the workspace's plan includes it (always without a plan)"`
}

// PlanSettingLimitOutput is a limit a plan can set on workspace settings.
type PlanSettingLimitOutput struct {
	Key         string  `json:"key"                   description:"Limit key"                                validate:"required"`
	Title       string  `json:"title"                 description:"Translated title"                         validate:"required"`
	Description string  `json:"description,omitempty" description:"Translated description"`
	Value       *uint64 `json:"value"                 description:"The plan's limit; null when it sets none"`
}

// PlanQuotaOutput is a usage quota of a plan.
type PlanQuotaOutput struct {
	Key   string  `json:"key"   description:"Quota key: users, storage, messages, projects, documents, call_time or call_participants"                                   validate:"required"`
	Title string  `json:"title" description:"Translated title"                                                                                                           validate:"required"`
	Unit  string  `json:"unit"  description:"Unit of limit and used: count, bytes or seconds"                                                                            validate:"required,oneof=count bytes seconds"`
	Limit *uint64 `json:"limit" description:"The plan's quota; null when unlimited"`
	Used  *uint64 `json:"used"  description:"What the workspace uses (call time: this calendar month, UTC); null when it is not a usage (call_participants is per call)"`
}

// GroupOutput is a group of members of the workspace.
type GroupOutput struct {
	ID           types.IDV7 `json:"id"                    validate:"required"`
	Name         string     `json:"name"                  validate:"required"`
	Description  string     `json:"description,omitempty"`
	MembersCount uint64     `json:"members_count"                             description:"Members of the group who are active members of the workspace"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// GroupsOutput is a page of groups.
type GroupsOutput struct {
	List []GroupOutput `json:"list" validate:"required"`
}

// GroupMemberOutput is a member of a group.
type GroupMemberOutput struct {
	WorkspaceMemberOutput

	AddedOn time.Time `json:"added_on" description:"When they were added to the group"`
}

// GroupMembersOutput is a page of group members.
type GroupMembersOutput struct {
	List []GroupMemberOutput `json:"list" validate:"required"`
}

func getGroupOutput(g groups.Group) GroupOutput {
	out := GroupOutput{
		ID:           g.ID,
		Name:         g.Name,
		MembersCount: numbers.Unsigned[uint64](g.MembersCount),
		CreatedAt:    g.CreatedAt,
		UpdatedAt:    g.UpdatedAt,
	}
	if g.Description != nil {
		out.Description = *g.Description
	}
	return out
}

// PrincipalGroupOutput is a group access can be granted to.
type PrincipalGroupOutput struct {
	ID           types.IDV7 `json:"id"            validate:"required"`
	Name         string     `json:"name"          validate:"required"`
	MembersCount int64      `json:"members_count"                     description:"Its active members"`
}

// PrincipalProjectOutput is a project whose members or admins access can
// be granted to.
type PrincipalProjectOutput struct {
	ID           types.IDV7 `json:"id"                    validate:"required"`
	Name         string     `json:"name"                  validate:"required"`
	LucideIcon   string     `json:"lucide_icon,omitempty"`
	Private      bool       `json:"private"`
	MembersCount int64      `json:"members_count"`
	AdminsCount  int64      `json:"admins_count"`
}

// PrincipalChatOutput is a chat whose participants access can be granted
// to.
type PrincipalChatOutput struct {
	ID           types.IDV7 `json:"id"             validate:"required"`
	Kind         string     `json:"kind"           validate:"required" description:"group, channel or topic"`
	Visibility   string     `json:"visibility"     validate:"required" description:"public, closed or private"`
	Name         string     `json:"name,omitempty"                     description:"Empty for a group chat without a name"`
	MembersCount int64      `json:"members_count"`
}

// PrincipalsOutput is what access can be granted to, matching a search.
type PrincipalsOutput struct {
	WorkspaceMembersCount int64                    `json:"workspace_members_count" description:"The workspace's active members, for \"everyone in the workspace\""`
	Members               []WorkspaceMemberOutput  `json:"members"                 description:"Active members, by name"                                                       validate:"required"`
	Groups                []PrincipalGroupOutput   `json:"groups"                  description:"Groups, by name"                                                               validate:"required"`
	Projects              []PrincipalProjectOutput `json:"projects"                description:"Projects the caller can see, by name"                                          validate:"required"`
	Chats                 []PrincipalChatOutput    `json:"chats"                   description:"Chats the caller takes part in and public channels, but direct chats, by name" validate:"required"`
}

// ActivityProjectOutput is the project of an event.
type ActivityProjectOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
	Slug string     `json:"slug" validate:"required"`
}

// ActivityTargetOutput is what an event is about.
type ActivityTargetOutput struct {
	Kind   string      `json:"kind"             description:"task, sprint, milestone, document or member"                          validate:"required,oneof=task sprint milestone document member"`
	ID     *types.IDV7 `json:"id"               description:"The task, milestone, page or member; null for a sprint"`
	Name   string      `json:"name,omitempty"   description:"Its name: a task's, a milestone's, a page's, a member's display name"`
	Number uint64      `json:"number,omitempty" description:"A task's number (#123), or a sprint's"`
}

// ActivityGuestOutput is someone from outside the workspace, invited by
// email.
type ActivityGuestOutput struct {
	ID   types.IDV7 `json:"id"   validate:"required"`
	Name string     `json:"name" validate:"required"`
}

// ActivityOutput is something that changed in the workspace.
type ActivityOutput struct {
	ID      types.IDV7             `json:"id"      validate:"required"`
	Type    string                 `json:"type"    validate:"required" description:"task.created, task.completed, task.closed, task.reopened, sprint.started, sprint.closed, milestone.completed, page.created, page.published or member.joined"`
	Actor   *types.IDV7            `json:"actor"                       description:"Who did it; null when unknown, or for a guest"`
	Guest   *ActivityGuestOutput   `json:"guest"                       description:"Who approved a page from outside the workspace, instead of actor; null otherwise"`
	At      time.Time              `json:"at"      validate:"required"`
	Project *ActivityProjectOutput `json:"project"                     description:"The project; null outside projects"`
	Target  ActivityTargetOutput   `json:"target"  validate:"required"`
}

// ActivitiesOutput is a page of what changed in the workspace.
type ActivitiesOutput struct {
	List []ActivityOutput `json:"list" description:"Events, newest first" validate:"required"`
}

// getDomainOutput is the output of a domain.
func getDomainOutput(d domains.Domain) DomainOutput {
	return DomainOutput{
		ID:            d.ID,
		Domain:        d.Domain,
		Status:        string(d.Status),
		RecordName:    d.RecordName,
		RecordValue:   d.RecordValue,
		Created:       d.Created,
		VerifiedAt:    d.VerifiedAt,
		LastCheckedAt: d.LastCheckedAt,
		SuspendedAt:   d.SuspendedAt,
	}
}

// EndedSessionsOutput tells how many sessions ended.
type EndedSessionsOutput struct {
	Ended int `json:"ended" description:"How many sessions ended"`
}

// workspaceSettingValuesOutput gives the values a string setting takes,
// labels translated; nil for none.
func workspaceSettingValuesOutput(options []settings.Option, loc i18n.Locale) []WorkspaceSettingValueOutput {
	if len(options) == 0 {
		return nil
	}
	res := make([]WorkspaceSettingValueOutput, 0, len(options))
	for _, o := range options {
		label := o.Label
		if label != "" {
			label = loc.GetC(settings.SETTING_VALUE_CONTEXT, label)
		}
		res = append(res, WorkspaceSettingValueOutput{Value: o.Value, Label: label})
	}
	return res
}
