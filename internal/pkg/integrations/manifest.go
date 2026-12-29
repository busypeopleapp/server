package integrations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"busypeople.tech/server/pkg/slugs"
)

// Bounds of a manifest.
const (
	// MaxManifestSize is the largest manifest fetched, in bytes.
	MaxManifestSize = 64 << 10
	// MaxNameLength is the most characters of a name.
	MaxNameLength = 64
	// MaxDescriptionLength is the most characters of a description.
	MaxDescriptionLength = 500
	// MaxURLLength is the longest URL a manifest may give.
	MaxURLLength = 2048
	// MaxHandleLength is the longest mention handle.
	MaxHandleLength = 32
	// handleFallback is the handle of a name with no usable character.
	handleFallback = "bot"
)

// ErrInvalidManifest is returned for a manifest that is not valid JSON or
// breaks a rule; a *ManifestError tells which.
var ErrInvalidManifest = errors.New("invalid manifest")

// ManifestError lists what is wrong in a manifest. It wraps
// [ErrInvalidManifest].
type ManifestError struct {
	// Problems are the field and what is wrong with it, in English.
	Problems []string
}

// Error implements error.
func (e *ManifestError) Error() string {
	return "invalid manifest: " + strings.Join(e.Problems, "; ")
}

// Unwrap gives ErrInvalidManifest.
func (e *ManifestError) Unwrap() error {
	return ErrInvalidManifest
}

// Manifest is how an integration describes itself: what its bot is
// called, who publishes it and under which terms, where its setup page
// and webhook are, and the scopes and events it may ever get.
type Manifest struct {
	Name             string        `json:"name"`
	Summary          LocalizedText `json:"summary,omitempty"`
	Description      LocalizedText `json:"description,omitempty"`
	LogoURL          string        `json:"logo_url,omitempty"`
	HomepageURL      string        `json:"homepage_url,omitempty"`
	DocumentationURL string        `json:"documentation_url,omitempty"`
	ChangelogURL     string        `json:"changelog_url,omitempty"`
	TermsURL         string        `json:"terms_url,omitempty"`
	PrivacyURL       string        `json:"privacy_url,omitempty"`
	// License is an SPDX license expression, empty when not open source.
	License       string       `json:"license,omitempty"`
	SourceURL     string       `json:"source_url,omitempty"`
	Publisher     Publisher    `json:"publisher"`
	Support       Support      `json:"support"`
	Categories    []Category   `json:"categories,omitempty"`
	Screenshots   []Screenshot `json:"screenshots,omitempty"`
	Pricing       Pricing      `json:"pricing,omitempty"`
	DataLocations []string     `json:"data_location,omitempty"`
	SetupURL      string       `json:"setup_url"`
	// SettingsURL is where admins change the integration's own settings,
	// empty without any. Left out of the JSON then, so that the digest of a
	// manifest without it is the one from before the field.
	SettingsURL string  `json:"settings_url,omitempty"`
	WebhookURL  string  `json:"webhook_url,omitempty"`
	Scopes      []Scope `json:"scopes"`
	Events      []Event `json:"events,omitempty"`
	// DirectChats tells whether people may write to the bot in a direct
	// chat: they may when empty. Left out of the JSON then, as SettingsURL.
	DirectChats DirectChats `json:"direct_chats,omitempty"`
}

// DirectChats is what people may do in a direct chat with a bot.
type DirectChats string

const (
	// DirectChatsOpen lets people write to the bot, as when not given.
	DirectChatsOpen DirectChats = "open"
	// DirectChatsReadOnly is a bot that only sends messages: people read
	// them, and cannot answer.
	DirectChatsReadOnly DirectChats = "read_only"
)

// ParseManifest reads and checks a manifest: texts are trimmed, locales
// the server does not know dropped, scopes, events and categories put in
// a stable order without duplicates.
// Unknown fields are ignored. A *ManifestError tells what is wrong.
func ParseManifest(b []byte) (Manifest, error) {
	return parseManifest(b, false)
}

// parseManifest is [ParseManifest], its URLs allowed to be plain http
// with local (see [SettingsAllowLocal]).
func parseManifest(b []byte, local bool) (Manifest, error) {
	if len(b) > MaxManifestSize {
		return Manifest{}, &ManifestError{Problems: []string{fmt.Sprintf("larger than %d bytes", MaxManifestSize)}}
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, &ManifestError{Problems: []string{"not a JSON object: " + err.Error()}}
	}
	m = m.normalized()
	if problems := m.check(local); len(problems) > 0 {
		return Manifest{}, &ManifestError{Problems: problems}
	}
	return m, nil
}

// Digest identifies the manifest's content: an admin approves the one
// they saw.
func (m Manifest) Digest() string {
	b, _ := json.Marshal(m) //nolint:errchkjson // plain strings and slices
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// JSON is the manifest as stored.
func (m Manifest) JSON() []byte {
	b, _ := json.Marshal(m) //nolint:errchkjson // plain strings and slices
	return b
}

// BaseHandle is the mention handle derived from the name, before it is
// made unique in the workspace.
func (m Manifest) BaseHandle() string {
	base := slugs.Base(m.Name, handleFallback)
	if len(base) > MaxHandleLength {
		base = strings.TrimRight(base[:MaxHandleLength], "-")
	}
	return base
}

// manifestFromJSON reads a stored manifest.
func manifestFromJSON(b []byte) (Manifest, error) {
	var m Manifest
	if len(b) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("failed to read a stored manifest: %w", err)
	}
	return m, nil
}

// normalized is the manifest with its texts trimmed and its scopes and
// events sorted.
func (m Manifest) normalized() Manifest {
	m.Name = strings.TrimSpace(m.Name)
	m.Summary = m.Summary.normalized()
	m.Description = m.Description.normalized()
	for _, u := range []*string{
		&m.LogoURL, &m.HomepageURL, &m.DocumentationURL, &m.ChangelogURL, &m.TermsURL, &m.PrivacyURL,
		&m.License, &m.SourceURL, &m.SetupURL, &m.SettingsURL, &m.WebhookURL,
	} {
		*u = strings.TrimSpace(*u)
	}
	m.Publisher = m.Publisher.normalized()
	m.Support = m.Support.normalized()
	m.Categories = slices.Clone(m.Categories)
	slices.SortFunc(m.Categories, func(a, b Category) int {
		return slices.Index(Categories, a) - slices.Index(Categories, b)
	})
	m.Categories = slices.Compact(m.Categories)
	if m.Screenshots != nil {
		shots := make([]Screenshot, len(m.Screenshots))
		for n, s := range m.Screenshots {
			shots[n] = Screenshot{URL: strings.TrimSpace(s.URL), Caption: s.Caption.normalized()}
		}
		m.Screenshots = shots
	}
	m.DataLocations = slices.Clone(m.DataLocations)
	for n, c := range m.DataLocations {
		m.DataLocations[n] = strings.ToUpper(strings.TrimSpace(c))
	}
	slices.Sort(m.DataLocations)
	m.DataLocations = slices.Compact(m.DataLocations)
	slices.SortFunc(m.Scopes, func(a, b Scope) int {
		return slices.Index(Scopes, a) - slices.Index(Scopes, b)
	})
	m.Scopes = slices.Compact(m.Scopes)
	slices.Sort(m.Events)
	m.Events = slices.Compact(m.Events)
	if m.DirectChats == DirectChatsOpen {
		// The default: the same manifest as one that does not say it.
		m.DirectChats = ""
	}
	if m.Scopes == nil {
		m.Scopes = []Scope{}
	}
	return m
}

// check lists what breaks the rules; local allows plain http URLs.
func (m Manifest) check(local bool) []string {
	var problems []string
	switch n := utf8.RuneCountInString(m.Name); {
	case n == 0:
		problems = append(problems, "name: required")
	case n > MaxNameLength:
		problems = append(problems, fmt.Sprintf("name: at most %d characters", MaxNameLength))
	}
	problems = append(problems, m.Description.check("description", true, MaxDescriptionLength)...)
	problems = append(problems, m.Summary.check("summary", false, MaxSummaryLength)...)
	for _, f := range []struct {
		name     string
		value    string
		required bool
	}{
		{"logo_url", m.LogoURL, false},
		{"homepage_url", m.HomepageURL, true},
		{"documentation_url", m.DocumentationURL, false},
		{"changelog_url", m.ChangelogURL, false},
		{"terms_url", m.TermsURL, true},
		{"privacy_url", m.PrivacyURL, true},
		{"source_url", m.SourceURL, false},
		{"setup_url", m.SetupURL, true},
		{"settings_url", m.SettingsURL, false},
		{"webhook_url", m.WebhookURL, false},
	} {
		if p := checkURL(f.value, f.required, local); p != "" {
			problems = append(problems, f.name+": "+p)
		}
	}
	problems = append(problems, m.checkMetadata(local)...)
	if m.DirectChats != "" && m.DirectChats != DirectChatsReadOnly {
		problems = append(problems, fmt.Sprintf("direct_chats: %q is neither open nor read_only", m.DirectChats))
	}
	if len(m.Scopes) == 0 {
		problems = append(problems, "scopes: at least one")
	}
	for _, s := range m.Scopes {
		if !s.Known() {
			problems = append(problems, fmt.Sprintf("scopes: unknown scope %q", s))
		}
	}
	for _, e := range m.Events {
		switch {
		case !e.Known():
			problems = append(problems, fmt.Sprintf("events: unknown event %q", e))
		case !e.Allowed(m.Scopes):
			problems = append(problems, fmt.Sprintf("events: %q needs the read scope of its area", e))
		}
	}
	return problems
}

// checkURL tells what is wrong with a URL of the manifest: it must be an
// absolute https URL (or http with local), without credentials nor
// fragment.
func checkURL(raw string, required, local bool) string {
	if raw == "" {
		if required {
			return "required"
		}
		return ""
	}
	if len(raw) > MaxURLLength {
		return fmt.Sprintf("at most %d characters", MaxURLLength)
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return "not a URL"
	case (u.Scheme != "https" && (!local || u.Scheme != "http")) || u.Host == "":
		return "must be an https URL"
	case u.User != nil:
		return "must not hold credentials"
	case u.Fragment != "":
		return "must not have a fragment"
	}
	return ""
}
