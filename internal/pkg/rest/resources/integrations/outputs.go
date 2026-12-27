package integrations

import (
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// States of an integration, as its admins see it.
const (
	// StateSetupPending: added, its setup not done yet.
	StateSetupPending = "setup_pending"
	// StateActive: working.
	StateActive = "active"
	// StateUpdatePending: working, an update waits for approval.
	StateUpdatePending = "update_pending"
	// StateWebhooksPaused: working, but its webhook failed for a day and
	// its events wait (webhook.state paused).
	StateWebhooksPaused = "webhooks_paused"
	// StateStopped: a switch is off (stopped_by).
	StateStopped = "stopped"
)

// IntegrationOutput is an integration of the workspace.
type IntegrationOutput struct {
	ListingOutput

	ID              types.IDV7             `json:"id"                     validate:"required"`
	ManifestURL     string                 `json:"manifest_url"           validate:"required"`
	Name            string                 `json:"name"                   validate:"required"                                                                   description:"Its name, its bot's display name"`
	Description     string                 `json:"description,omitempty"                                                                                        description:"What it does, in the request's locale, else in English"`
	LogoURL         *string                `json:"logo_url"                                                                                                     description:"Its logo, served by the API (GET /integrations/{id}/logo, its v parameter changing with the logo), never the URL of the manifest; null without a usable one"`
	HomepageURL     string                 `json:"homepage_url,omitempty"`
	SetupURL        string                 `json:"setup_url"              validate:"required"`
	SettingsURL     string                 `json:"settings_url,omitempty"                                                                                       description:"Where admins change its own settings, on its site; left out without any. Open it through POST /integrations/{id}/settings"`
	CanOpenSettings bool                   `json:"can_open_settings"                                                                                            description:"POST /integrations/{id}/settings answers: its manifest has a settings_url, it is set up and integrations are on"`
	Handle          string                 `json:"handle"                 validate:"required"                                                                   description:"How people mention its bot, without the @"`
	Bot             types.IDV7             `json:"bot"                    validate:"required"                                                                   description:"Its bot, a member of the workspace"`
	State           string                 `json:"state"                  validate:"required,oneof=setup_pending active update_pending webhooks_paused stopped" description:"setup_pending until it exchanged its setup code; stopped while a switch is off (stopped_by); webhooks_paused while its webhook is paused; update_pending while an update waits for approval; else active"`
	StoppedBy       *string                `json:"stopped_by"                                                                                                   description:"The switch that is off: instance, plan or workspace; null while integrations are on"`
	Scopes          []string               `json:"scopes"                 validate:"required"                                                                   description:"The scopes approved"`
	Events          []string               `json:"events"                 validate:"required"                                                                   description:"The events approved"`
	Update          *UpdateOutput          `json:"update"                                                                                                       description:"The update waiting for approval; null without one"`
	Delivery        string                 `json:"delivery"               validate:"required,oneof=webhook websocket"                                           description:"How it gets its events: webhook when its manifest names one, else websocket"`
	WebhookURL      string                 `json:"webhook_url,omitempty"`
	Webhook         *WebhookOutput         `json:"webhook"                                                                                                      description:"How its webhook fares; null when it gets its events over the WebSocket"`
	Warning         *ManifestWarningOutput `json:"manifest_warning"                                                                                             description:"The problem with the latest fetch of its manifest (unreachable, invalid): the approved one stays; null when it went well"`
	AddedBy         *types.IDV7            `json:"added_by"                                                                                                     description:"The admin who added it, null once their account is gone"`
	AddedAt         time.Time              `json:"added_at"               validate:"required"`
}

// ListingOutput is what an integration's manifest tells about it besides
// what it does: who publishes it, under which terms, where to get help.
// An integration added before manifests had to name them may lack the
// required ones.
type ListingOutput struct {
	Summary          string             `json:"summary,omitempty"           description:"A one-line tagline, in the request's locale, else in English"`
	DocumentationURL string             `json:"documentation_url,omitempty"`
	ChangelogURL     string             `json:"changelog_url,omitempty"`
	TermsURL         string             `json:"terms_url,omitempty"         description:"Its terms of service"`
	PrivacyURL       string             `json:"privacy_url,omitempty"       description:"Its privacy policy"`
	License          *string            `json:"license"                     description:"Its SPDX license expression (MIT, MIT OR Apache-2.0); null when it is not open source"`
	SourceURL        string             `json:"source_url,omitempty"        description:"Its source code, given with a license"`
	Publisher        *PublisherOutput   `json:"publisher"                   description:"Who publishes it; null for an integration added before manifests had to name one"`
	Support          *SupportOutput     `json:"support"                     description:"Where to get help; null for an integration added before manifests had to name one"`
	Categories       []string           `json:"categories"                                                                                                                                     validate:"required,dive,oneof=communication productivity project_management developer_tools automation analytics other"`
	Screenshots      []ScreenshotOutput `json:"screenshots"                                                                                                                                    validate:"required"`
	Pricing          *string            `json:"pricing"                     description:"What it costs; null when its manifest does not tell"                                                  validate:"omitempty,oneof=free freemium paid"`
	DataLocations    []string           `json:"data_location"               description:"The countries it keeps its data in (ISO 3166-1 alpha-2 codes); empty when its manifest does not tell" validate:"required"`
}

// PublisherOutput is who publishes an integration.
type PublisherOutput struct {
	Name  string `json:"name"          validate:"required"`
	Email string `json:"email"         validate:"required"`
	URL   string `json:"url,omitempty"`
}

// SupportOutput is where an integration's users get help: a URL, an
// email address or both.
type SupportOutput struct {
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// ScreenshotOutput is a picture of an integration at work.
type ScreenshotOutput struct {
	URL     string `json:"url"               validate:"required"`
	Caption string `json:"caption,omitempty"                     description:"In the request's locale, else in English"`
}

// UpdateOutput is an update of an integration waiting for approval: its
// manifest's scopes and events, and what they add.
type UpdateOutput struct {
	Name           string   `json:"name"            validate:"required"`
	Scopes         []string `json:"scopes"          validate:"required"`
	Events         []string `json:"events"          validate:"required"`
	AddedScopes    []string `json:"added_scopes"    validate:"required" description:"The scopes it asks for beyond the approved ones"`
	AddedEvents    []string `json:"added_events"    validate:"required" description:"The events it asks for beyond the approved ones"`
	ManifestDigest string   `json:"manifest_digest" validate:"required" description:"To send back when approving it"`
}

// ManifestWarningOutput is a problem with the latest fetch of a manifest.
type ManifestWarningOutput struct {
	Message string    `json:"message" validate:"required"`
	Since   time.Time `json:"since"   validate:"required"`
}

// WebhookOutput is how an integration's webhook fares.
type WebhookOutput struct {
	State        string     `json:"state"         validate:"required,oneof=active paused" description:"paused after failing for a day: its events wait until an admin resumes it (POST /integrations/{id}/webhooks/resume) or it answers a probe, every 15 minutes"`
	FailingSince *time.Time `json:"failing_since"                                         description:"When its failures began; null while it answers"`
	PausedAt     *time.Time `json:"paused_at"                                             description:"When it was paused; null while active"`
	Pending      int64      `json:"pending"                                               description:"Deliveries waiting"`
	Dropped      int64      `json:"dropped"                                               description:"Deliveries dropped past its backlog, over the last 7 days"`
}

// DeliveryOutput is a webhook delivery of the delivery log.
type DeliveryOutput struct {
	Event         types.IDV7 `json:"event"           validate:"required"                                           description:"The event's id, its X-BusyPeople-Event-Id"`
	Type          string     `json:"type"            validate:"required"                                           description:"The event's type"`
	State         string     `json:"state"           validate:"required,oneof=pending delivered dropped"`
	Attempts      int32      `json:"attempts"        validate:"min=0"`
	NextAttemptAt *time.Time `json:"next_attempt_at"                                                               description:"When a pending one is tried again"`
	LastAttemptAt *time.Time `json:"last_attempt_at"`
	LastStatus    *int32     `json:"last_status"                                                                   description:"The HTTP status of the last answer; null without one"`
	LastError     *string    `json:"last_error"                                                                    description:"Why the last attempt failed"`
	DroppedReason *string    `json:"dropped_reason"  validate:"omitempty,oneof=backlog expired removed no_webhook" description:"Why it was given up: backlog (past the integration's webhook backlog), expired (failing for a day), removed (with the integration) or no_webhook (its manifest no longer names one)"`
	DeliveredAt   *time.Time `json:"delivered_at"`
	CreatedAt     time.Time  `json:"created_at"      validate:"required"`
}

// DeliveriesListOutput lists an integration's deliveries.
type DeliveriesListOutput struct {
	List []DeliveryOutput `json:"list" validate:"required"`
}

// ListOutput is the workspace's integrations.
type ListOutput struct {
	List  []IntegrationOutput `json:"list"  validate:"required" description:"Oldest first"`
	Count int                 `json:"count"                     description:"How many the workspace has"`
	Max   int64               `json:"max"                       description:"How many it may have: the lower of its setting and its plan's limit; adding is refused past it, the ones already added stay"`
}

// PreviewOutput is a manifest fetched and checked, before adding it.
type PreviewOutput struct {
	ListingOutput

	Name           string   `json:"name"                   validate:"required"`
	Description    string   `json:"description,omitempty"                      description:"What it does, in the request's locale, else in English"`
	LogoURL        string   `json:"logo_url,omitempty"                         description:"The logo URL of the manifest, on the integration's server: show logo instead"`
	Logo           *string  `json:"logo"                                       description:"The manifest's logo, fetched for the preview: a data URL (data:image/png;base64,...) of a PNG of 128 pixels at most; null without one, or when it could not be fetched in time or is not a usable image"`
	HomepageURL    string   `json:"homepage_url,omitempty"`
	SetupURL       string   `json:"setup_url"              validate:"required"`
	SettingsURL    string   `json:"settings_url,omitempty"                     description:"Where admins change its own settings, on its site; left out without any"`
	WebhookURL     string   `json:"webhook_url,omitempty"`
	Scopes         []string `json:"scopes"                 validate:"required"`
	Events         []string `json:"events"                 validate:"required"`
	ManifestDigest string   `json:"manifest_digest"        validate:"required" description:"To send back when adding it: the admin adds what they saw"`
}

// AddOutput is the integration added, and where to send the admin's
// browser to set it up.
type AddOutput struct {
	Integration   IntegrationOutput `json:"integration"    validate:"required"`
	SetupRedirect string            `json:"setup_redirect" validate:"required" description:"The integration's setup_url with a single-use code (5 minutes), installation, api_url and return_url: open it in the same tab"`
}

// SetupRedirectOutput is where to send the admin's browser to set an
// integration up.
type SetupRedirectOutput struct {
	SetupRedirect string `json:"setup_redirect" validate:"required" description:"The integration's setup_url with a single-use code (5 minutes), installation, api_url and return_url: open it in the same tab"`
}

// SettingsRedirectOutput is where to send the admin's browser to change an
// integration's own settings.
type SettingsRedirectOutput struct {
	SettingsRedirect string `json:"settings_redirect" validate:"required" description:"The integration's settings_url with a single-use code (5 minutes), installation, api_url and return_url: open it in a new tab"`
}

// SettingsAdminOutput is the admin who opened an integration's settings.
type SettingsAdminOutput struct {
	UserID            types.IDV7 `json:"user_id"             validate:"required"`
	Name              string     `json:"name"                validate:"required" description:"Their first and last names, else their nickname, else their email"`
	EffectiveLocale   string     `json:"effective_locale"    validate:"required" description:"The language to write to them in: theirs, else the workspace's default, else en_US"`
	EffectiveTimeZone string     `json:"effective_time_zone" validate:"required" description:"The time zone (IANA name) that applies to them: theirs, else the workspace's, else UTC"`
	ReturnURL         string     `json:"return_url"          validate:"required" description:"Where to send them back: the integration's page in the web app. Use it rather than the return_url of the query, which anyone may write"`
}

// CredentialsOutput is what an integration gets from the setup exchange.
// The secrets are given once.
type CredentialsOutput struct {
	InstallationID types.IDV7 `json:"installation_id" validate:"required" description:"The integration's id in this workspace: its OAuth client_id"`
	ClientSecret   string     `json:"client_secret"   validate:"required" description:"Its OAuth client_secret, for the client_credentials grant at token_url"`
	SigningSecret  string     `json:"signing_secret"  validate:"required" description:"The secret signing the webhooks sent to it"`
	TokenURL       string     `json:"token_url"       validate:"required"`
	APIURL         string     `json:"api_url"         validate:"required"`
	WorkspaceID    types.IDV7 `json:"workspace_id"    validate:"required"`
	WorkspaceSlug  string     `json:"workspace_slug"  validate:"required"`
	BotID          types.IDV7 `json:"bot_id"          validate:"required"`
	Scopes         []string   `json:"scopes"          validate:"required"`
	Events         []string   `json:"events"          validate:"required"`
}

// ScopeOutput is a scope and what it allows.
type ScopeOutput struct {
	Scope       string `json:"scope"       validate:"required"`
	Description string `json:"description" validate:"required"`
}

// ScopesListOutput is every scope.
type ScopesListOutput struct {
	List []ScopeOutput `json:"list" validate:"required"`
}

// CallTargetOutput is what a call acted on.
type CallTargetOutput struct {
	Type string `json:"type" validate:"required" description:"Kind of object: the path parameter's name without _id (task for {task_id}), or the route's resource for a plain {id} (projects, chats, documents, calendars, files...)"`
	ID   string `json:"id"   validate:"required" description:"Identifier of the object"`
}

// CallOutput is an API call of an integration.
type CallOutput struct {
	ID         types.IDV7        `json:"id"          validate:"required"`
	Method     string            `json:"method"      validate:"required"                                                        description:"HTTP method"`
	Route      string            `json:"route"       validate:"required"                                                        description:"The route's template (/projects/{id}/tasks), not the path called; unmatched when none matched"`
	Scope      *string           `json:"scope"                                                                                  description:"The integration scope the route declares, * for any integration; null for a route closed to integrations"`
	Status     int               `json:"status"      validate:"min=0"                                                           description:"HTTP status answered"`
	Outcome    string            `json:"outcome"     validate:"required,oneof=ok denied rate_limited client_error server_error" description:"ok (below 400), denied (the token does not allow it: IntegrationScope, or another workspace), rate_limited (429), client_error (other 4xx) or server_error (5xx)"`
	Target     *CallTargetOutput `json:"target"                                                                                 description:"What the path named, if anything"`
	DurationMS int64             `json:"duration_ms" validate:"min=0"`
	CreatedAt  time.Time         `json:"created_at"  validate:"required"`
}

// CallsListOutput lists an integration's calls.
type CallsListOutput struct {
	List []CallOutput `json:"list" validate:"required"`
}

// getIntegrationOutput is an integration as its admins see it, given
// whether integrations are on in the workspace (availability, nil when
// on) and how its webhook fares (nil: healthy).
func getIntegrationOutput(
	in module.Integration,
	availability error,
	webhook *module.WebhookHealth,
	publicURL string,
	locale repository.Locale,
) IntegrationOutput {
	out := IntegrationOutput{
		ID:            in.ID,
		ManifestURL:   in.ManifestURL,
		Name:          in.Manifest.Name,
		Description:   in.Manifest.Description.Resolve(locale),
		HomepageURL:   in.Manifest.HomepageURL,
		SetupURL:      in.Manifest.SetupURL,
		SettingsURL:   in.Manifest.SettingsURL,
		Handle:        in.Handle,
		Bot:           in.Bot,
		Scopes:        scopeStrings(in.Manifest.Scopes),
		Events:        eventStrings(in.Manifest.Events),
		Delivery:      in.Delivery(),
		WebhookURL:    in.Manifest.WebhookURL,
		AddedBy:       in.AddedBy,
		AddedAt:       in.AddedAt,
		ListingOutput: getListingOutput(in.Manifest, locale),
	}
	if p := in.LogoPath(); p != "" {
		out.LogoURL = new(publicURL + p)
	}
	if in.Pending != nil {
		out.Update = &UpdateOutput{
			Name:           in.Pending.Name,
			Scopes:         scopeStrings(in.Pending.Scopes),
			Events:         eventStrings(in.Pending.Events),
			AddedScopes:    scopeStrings(addedScopes(in.Manifest.Scopes, in.Pending.Scopes)),
			AddedEvents:    eventStrings(addedEvents(in.Manifest.Events, in.Pending.Events)),
			ManifestDigest: in.PendingDigest,
		}
	}
	if in.Manifest.WebhookURL != "" {
		out.Webhook = &WebhookOutput{State: module.WebhookActive}
		if webhook != nil {
			out.Webhook = &WebhookOutput{
				State:        webhook.State,
				FailingSince: webhook.FailingSince,
				PausedAt:     webhook.PausedAt,
				Pending:      webhook.Pending,
				Dropped:      webhook.Dropped,
			}
		}
	}
	if in.Warning != nil && in.WarningSince != nil {
		out.Warning = &ManifestWarningOutput{Message: *in.Warning, Since: *in.WarningSince}
	}
	out.CanOpenSettings = availability == nil && in.CanOpenSettings()
	var unavailable *module.UnavailableError
	switch {
	case errors.As(availability, &unavailable):
		out.State = StateStopped
		out.StoppedBy = new(string(unavailable.By))
	case !in.SetUp:
		out.State = StateSetupPending
	case out.Webhook != nil && out.Webhook.State == module.WebhookPaused:
		out.State = StateWebhooksPaused
	case in.Pending != nil:
		out.State = StateUpdatePending
	default:
		out.State = StateActive
	}
	return out
}

// getDeliveryOutput is a delivery of the log.
func getDeliveryOutput(d module.Delivery) DeliveryOutput {
	return DeliveryOutput{
		Event:         d.Event,
		Type:          string(d.Type),
		State:         d.State,
		Attempts:      d.Attempts,
		NextAttemptAt: d.NextAttemptAt,
		LastAttemptAt: d.LastAttemptAt,
		LastStatus:    d.LastStatus,
		LastError:     d.LastError,
		DroppedReason: d.DroppedReason,
		DeliveredAt:   d.DeliveredAt,
		CreatedAt:     d.CreatedAt,
	}
}

// getPreviewOutput is a manifest previewed.
func getPreviewOutput(p module.Preview, locale repository.Locale) PreviewOutput {
	out := PreviewOutput{
		Name:           p.Manifest.Name,
		Description:    p.Manifest.Description.Resolve(locale),
		LogoURL:        p.Manifest.LogoURL,
		HomepageURL:    p.Manifest.HomepageURL,
		SetupURL:       p.Manifest.SetupURL,
		SettingsURL:    p.Manifest.SettingsURL,
		WebhookURL:     p.Manifest.WebhookURL,
		Scopes:         scopeStrings(p.Manifest.Scopes),
		Events:         eventStrings(p.Manifest.Events),
		ManifestDigest: p.Digest,
		ListingOutput:  getListingOutput(p.Manifest, locale),
	}
	if len(p.Logo) > 0 {
		out.Logo = new("data:image/png;base64," + base64.StdEncoding.EncodeToString(p.Logo))
	}
	return out
}

// getListingOutput is what a manifest tells about its integration, its
// texts in a locale.
func getListingOutput(m module.Manifest, locale repository.Locale) ListingOutput {
	out := ListingOutput{
		Summary:          m.Summary.Resolve(locale),
		DocumentationURL: m.DocumentationURL,
		ChangelogURL:     m.ChangelogURL,
		TermsURL:         m.TermsURL,
		PrivacyURL:       m.PrivacyURL,
		SourceURL:        m.SourceURL,
		Categories:       slicesteroid.Map(m.Categories, func(c module.Category) string { return string(c) }),
		Screenshots: slicesteroid.Map(m.Screenshots, func(s module.Screenshot) ScreenshotOutput {
			return ScreenshotOutput{URL: s.URL, Caption: s.Caption.Resolve(locale)}
		}),
		DataLocations: slices.Clone(m.DataLocations),
	}
	if out.DataLocations == nil {
		out.DataLocations = []string{}
	}
	if m.License != "" {
		out.License = new(m.License)
	}
	if m.Pricing != "" {
		out.Pricing = new(string(m.Pricing))
	}
	if m.Publisher != (module.Publisher{}) {
		out.Publisher = &PublisherOutput{Name: m.Publisher.Name, Email: m.Publisher.Email, URL: m.Publisher.URL}
	}
	if m.Support != (module.Support{}) {
		out.Support = &SupportOutput{URL: m.Support.URL, Email: m.Support.Email}
	}
	return out
}

// addedScopes lists the scopes `to` asks for that `from` does not grant.
func addedScopes(from, to []module.Scope) []module.Scope {
	out := []module.Scope{}
	for _, s := range to {
		if !module.Grants(from, s) {
			out = append(out, s)
		}
	}
	return out
}

// addedEvents lists the events `to` has and `from` has not.
func addedEvents(from, to []module.Event) []module.Event {
	out := []module.Event{}
	for _, e := range to {
		if !slices.Contains(from, e) {
			out = append(out, e)
		}
	}
	return out
}

// scopeStrings gives scopes as strings, never nil.
func scopeStrings(in []module.Scope) []string {
	out := make([]string, len(in))
	for n, s := range in {
		out[n] = string(s)
	}
	return out
}

// eventStrings gives events as strings, never nil.
func eventStrings(in []module.Event) []string {
	out := make([]string, len(in))
	for n, e := range in {
		out[n] = string(e)
	}
	return out
}
