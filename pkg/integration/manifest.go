package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// The paths a [Bot] serves under its [Manifest.BaseURL].
const (
	// ManifestPath serves the manifest a workspace admin adds by its URL.
	ManifestPath = "/manifest.json"
	// SetupPath is the manifest's setup_url: the admin's browser lands
	// there with the single-use setup code.
	SetupPath = "/setup"
	// SettingsPath is the manifest's settings_url, with [WithSettings]: a
	// workspace admin's browser lands there with a single-use code telling
	// who they are.
	SettingsPath = "/settings"
	// EventsPath is the manifest's webhook_url, with [Webhook] delivery.
	EventsPath = "/events"
)

// Delivery is how an integration receives its events.
type Delivery int

const (
	// Webhook delivery: the manifest names a webhook_url (BaseURL +
	// [EventsPath]) the server posts the events to.
	Webhook Delivery = iota
	// WebSocket delivery: the manifest names no webhook_url, and the
	// integration opens the realtime WebSocket itself ([Bot.Stream]), so
	// nothing has to reach it but its manifest and setup page.
	WebSocket
)

// Manifest describes an integration. The [Bot] serves it as JSON at
// BaseURL + [ManifestPath], with its setup_url and, for [Webhook]
// delivery, its webhook_url derived from BaseURL, as its settings_url is
// with [WithSettings]. [Manifest.Validate]
// checks the fields the server requires.
type Manifest struct {
	// Name is the bot's display name (1 to 64 characters); its mention
	// handle is derived from it.
	Name string
	// Summary is a one-line tagline per locale, keyed by locale code
	// (en_US, fr_FR), shown in the catalog (120 characters at most);
	// optional, with en_US when given.
	Summary map[string]string
	// Description is what the integration does per locale, keyed by
	// locale code (en_US, fr_FR), shown when adding the integration and on
	// the bot's profile (500 characters at most). en_US is required; the
	// server falls back to it and ignores the locales it does not know.
	Description map[string]string
	// LogoURL is an https URL of the bot's picture: a PNG, JPEG, WebP, GIF
	// or ICO image (not SVG) of 256 KiB and 4 megapixels at most. The server
	// scales it down to 256 pixels, and ignores one it cannot use.
	LogoURL string
	// HomepageURL is the integration's site, an https URL (required).
	HomepageURL string
	// DocumentationURL tells how to use the integration.
	DocumentationURL string
	// ChangelogURL lists the integration's changes.
	ChangelogURL string
	// TermsURL is the integration's terms of service (required).
	TermsURL string
	// PrivacyURL is the integration's privacy policy (required).
	PrivacyURL string
	// License is the integration's SPDX license expression (MIT,
	// MIT OR Apache-2.0); empty when it is not open source.
	License string
	// SourceURL is the integration's source code, required with a
	// License.
	SourceURL string
	// Publisher is who publishes the integration (required).
	Publisher Publisher
	// Support is where its users get help: a URL, an email address or
	// both (required).
	Support Support
	// Categories are the kinds of integration it is, 3 at most.
	Categories []Category
	// Screenshots are pictures of it at work, 5 at most.
	Screenshots []Screenshot
	// Pricing is what it costs.
	Pricing Pricing
	// DataLocations are the countries it keeps its data in, as ISO
	// 3166-1 alpha-2 codes (FR, US).
	DataLocations []string
	// BaseURL is where the bot is reached (https in production), without
	// a trailing slash; it may have a path, such as
	// https://example.com/hello.
	BaseURL string
	// Scopes are what the integration may read and write.
	Scopes []Scope
	// Events are the events it wants, beyond those its handlers add
	// ([Bot.On], [Bot.OnMention]...).
	Events []EventType
	// Delivery is how it receives its events: [Webhook] by default.
	Delivery Delivery
	// DirectChats tells whether people may write to the bot in its direct
	// chats: [DirectChatsOpen] by default.
	DirectChats DirectChats
}

// DirectChats tells what people may do in the direct chats of a bot.
type DirectChats string

const (
	// DirectChatsOpen lets people write to the bot.
	DirectChatsOpen DirectChats = "open"
	// DirectChatsReadOnly is for a bot that only sends messages: people
	// cannot write to it, send it files or call it. They still use the
	// actions of its messages, react to them, and mention it in channels.
	DirectChatsReadOnly DirectChats = "read_only"
)

// Publisher is who publishes an integration.
type Publisher struct {
	// Name is the publisher's name (1 to 64 characters).
	Name string `json:"name"`
	// Email is where the workspace admins reach the publisher.
	Email string `json:"email"`
	// URL is the publisher's site.
	URL string `json:"url,omitempty"`
}

// Support is where an integration's users get help.
type Support struct {
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// Screenshot is a picture of an integration at work.
type Screenshot struct {
	URL string `json:"url"`
	// Caption is a text per locale, with en_US when given.
	Caption map[string]string `json:"caption,omitempty"`
}

// Category is a kind of integration, for the catalog.
type Category string

// The categories.
const (
	CategoryCommunication     Category = "communication"
	CategoryProductivity      Category = "productivity"
	CategoryProjectManagement Category = "project_management"
	CategoryDeveloperTools    Category = "developer_tools"
	CategoryAutomation        Category = "automation"
	CategoryAnalytics         Category = "analytics"
	CategoryOther             Category = "other"
)

// Pricing is what an integration costs.
type Pricing string

// The pricings.
const (
	PricingFree     Pricing = "free"
	PricingFreemium Pricing = "freemium"
	PricingPaid     Pricing = "paid"
)

// defaultLocale is the locale every localized text needs.
const defaultLocale = "en_US"

// Validate tells which fields the server requires are missing. It checks
// their presence, not their form (https URLs, lengths, SPDX expression,
// country codes), which the server checks when it reads the manifest.
func (m *Manifest) Validate() error {
	var missing []string
	need := func(field string, ok bool) {
		if !ok {
			missing = append(missing, field)
		}
	}
	need("Name", strings.TrimSpace(m.Name) != "")
	need("Description[en_US]", strings.TrimSpace(m.Description[defaultLocale]) != "")
	if len(m.Summary) > 0 {
		need("Summary[en_US]", strings.TrimSpace(m.Summary[defaultLocale]) != "")
	}
	need("HomepageURL", m.HomepageURL != "")
	need("TermsURL", m.TermsURL != "")
	need("PrivacyURL", m.PrivacyURL != "")
	need("Publisher.Name", m.Publisher.Name != "")
	need("Publisher.Email", m.Publisher.Email != "")
	need("Support.URL or Support.Email", m.Support.URL != "" || m.Support.Email != "")
	if m.License != "" {
		need("SourceURL (with a License)", m.SourceURL != "")
	}
	need("BaseURL", m.BaseURL != "")
	need("Scopes", len(m.Scopes) > 0)
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalidManifest, strings.Join(missing, ", "))
	}
	return nil
}

// manifestDocument is the manifest's JSON, as the server reads it.
type manifestDocument struct {
	Name             string            `json:"name"`
	Summary          map[string]string `json:"summary,omitempty"`
	Description      map[string]string `json:"description,omitempty"`
	LogoURL          string            `json:"logo_url,omitempty"`
	HomepageURL      string            `json:"homepage_url,omitempty"`
	DocumentationURL string            `json:"documentation_url,omitempty"`
	ChangelogURL     string            `json:"changelog_url,omitempty"`
	TermsURL         string            `json:"terms_url,omitempty"`
	PrivacyURL       string            `json:"privacy_url,omitempty"`
	License          string            `json:"license,omitempty"`
	SourceURL        string            `json:"source_url,omitempty"`
	Publisher        *Publisher        `json:"publisher,omitempty"`
	Support          *Support          `json:"support,omitempty"`
	Categories       []Category        `json:"categories,omitempty"`
	Screenshots      []Screenshot      `json:"screenshots,omitempty"`
	Pricing          Pricing           `json:"pricing,omitempty"`
	DataLocations    []string          `json:"data_location,omitempty"`
	SetupURL         string            `json:"setup_url"`
	SettingsURL      string            `json:"settings_url,omitempty"`
	WebhookURL       string            `json:"webhook_url,omitempty"`
	Scopes           []Scope           `json:"scopes"`
	Events           []EventType       `json:"events,omitempty"`
	DirectChats      DirectChats       `json:"direct_chats,omitempty"`
}

// document is the manifest as JSON, with the events of the handlers, and a
// settings_url when the integration has settings.
func (m *Manifest) document(handled []EventType, settings bool) manifestDocument {
	base := strings.TrimSuffix(m.BaseURL, "/")
	events := slices.Concat(m.Events, handled)
	slices.Sort(events)
	d := manifestDocument{
		Name:             m.Name,
		Summary:          m.Summary,
		Description:      m.Description,
		LogoURL:          m.LogoURL,
		HomepageURL:      m.HomepageURL,
		DocumentationURL: m.DocumentationURL,
		ChangelogURL:     m.ChangelogURL,
		TermsURL:         m.TermsURL,
		PrivacyURL:       m.PrivacyURL,
		License:          m.License,
		SourceURL:        m.SourceURL,
		Categories:       m.Categories,
		Screenshots:      m.Screenshots,
		Pricing:          m.Pricing,
		DataLocations:    m.DataLocations,
		SetupURL:         base + SetupPath,
		Scopes:           m.Scopes,
		Events:           slices.Compact(events),
		DirectChats:      m.DirectChats,
	}
	if m.Publisher != (Publisher{}) {
		d.Publisher = &m.Publisher
	}
	if m.Support != (Support{}) {
		d.Support = &m.Support
	}
	if settings {
		d.SettingsURL = base + SettingsPath
	}
	if m.Delivery == Webhook {
		d.WebhookURL = base + EventsPath
	}
	return d
}

// serveManifest serves the manifest.
func (b *Bot) serveManifest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := json.Marshal(b.manifest.document(b.handledEvents(), b.opts.onSettings != nil))
	if err != nil {
		http.Error(w, "failed to encode the manifest", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body)
}
