package integrations

import (
	"fmt"
	"maps"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/github/go-spdx/v2/spdxexp"
	"golang.org/x/text/language"

	"busypeople.tech/server/internal/pkg/db/repository"
)

// Bounds of the manifest's metadata.
const (
	// MaxSummaryLength is the most characters of a summary.
	MaxSummaryLength = 120
	// MaxCaptionLength is the most characters of a screenshot's caption.
	MaxCaptionLength = 200
	// MaxPublisherNameLength is the most characters of a publisher's name.
	MaxPublisherNameLength = 64
	// MaxEmailLength is the longest email address.
	MaxEmailLength = 254
	// MaxLicenseLength is the longest SPDX license expression.
	MaxLicenseLength = 256
	// MaxCategories is the most categories of a manifest.
	MaxCategories = 3
	// MaxScreenshots is the most screenshots of a manifest.
	MaxScreenshots = 5
	// MaxDataLocations is the most countries a manifest lists its data in.
	MaxDataLocations = 20
)

// LocalizedText is a text per locale, keyed by its code (en_US, fr_FR):
// en_US is required.
type LocalizedText map[string]string

// Resolve is the text in a locale, else in en_US.
func (t LocalizedText) Resolve(locale repository.Locale) string {
	if s, ok := t[string(locale)]; ok {
		return s
	}
	return t[string(repository.LocaleEnUS)]
}

// Checked is the text trimmed, without the locales BusyPeople does not have
// yet, and what is wrong with it: en_US missing, a key that is no locale, or
// more than maxLength characters in one.
func (t LocalizedText) Checked(field string, maxLength int) (LocalizedText, []string) {
	n := t.normalized()
	return n, n.check(field, true, maxLength)
}

// Shown is the text in a locale, else in en_US, and the locale it is in.
func (t LocalizedText) Shown(locale repository.Locale) (string, repository.Locale) {
	if s, ok := t[string(locale)]; ok {
		return s, locale
	}
	return t[string(repository.LocaleEnUS)], repository.LocaleEnUS
}

// Publisher is who publishes an integration.
type Publisher struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	URL   string `json:"url,omitempty"`
}

// Support is where an integration's users get help: a URL, an email
// address or both.
type Support struct {
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// Screenshot is a picture of an integration at work.
type Screenshot struct {
	URL     string        `json:"url"`
	Caption LocalizedText `json:"caption,omitempty"`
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

// Categories lists every category, in the order they are shown.
var Categories = []Category{
	CategoryCommunication, CategoryProductivity, CategoryProjectManagement,
	CategoryDeveloperTools, CategoryAutomation, CategoryAnalytics, CategoryOther,
}

// Pricing is what an integration costs.
type Pricing string

// The pricings.
const (
	PricingFree     Pricing = "free"
	PricingFreemium Pricing = "freemium"
	PricingPaid     Pricing = "paid"
)

// Known tells whether the category exists.
func (c Category) Known() bool {
	return slices.Contains(Categories, c)
}

// Known tells whether the pricing exists.
func (p Pricing) Known() bool {
	switch p {
	case PricingFree, PricingFreemium, PricingPaid:
		return true
	default:
		return false
	}
}

// localeKey is the form of a locale code.
var localeKey = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}$`)

// normalized is the text trimmed, without empty texts nor well-formed
// locales the server does not know (an integration may add a locale
// before the server does). Malformed keys stay, for check to report.
func (t LocalizedText) normalized() LocalizedText {
	if len(t) == 0 {
		return nil
	}
	out := make(LocalizedText, len(t))
	for k, v := range t {
		v = strings.TrimSpace(v)
		if v == "" || (localeKey.MatchString(k) && !repository.Locale(k).Valid()) {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// check tells what is wrong with a localized text named field, at most
// maxLength characters per locale.
func (t LocalizedText) check(field string, required bool, maxLength int) []string {
	if len(t) == 0 {
		if required {
			return []string{field + ": required"}
		}
		return nil
	}
	var problems []string
	if _, ok := t[string(repository.LocaleEnUS)]; !ok {
		problems = append(problems, field+": en_US required")
	}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		if !localeKey.MatchString(k) {
			problems = append(problems, fmt.Sprintf("%s: %q is not a locale (such as en_US)", field, k))
			continue
		}
		if utf8.RuneCountInString(t[k]) > maxLength {
			problems = append(problems, fmt.Sprintf("%s.%s: at most %d characters", field, k, maxLength))
		}
	}
	return problems
}

// normalized is the publisher trimmed.
func (p Publisher) normalized() Publisher {
	p.Name = strings.TrimSpace(p.Name)
	p.Email = strings.TrimSpace(p.Email)
	p.URL = strings.TrimSpace(p.URL)
	return p
}

// normalized is the support trimmed.
func (s Support) normalized() Support {
	s.URL = strings.TrimSpace(s.URL)
	s.Email = strings.TrimSpace(s.Email)
	return s
}

// checkMetadata lists what breaks the rules in the manifest's metadata;
// local allows plain http URLs.
func (m Manifest) checkMetadata(local bool) []string {
	problems := m.Publisher.check(local)
	problems = append(problems, m.Support.check(local)...)
	if m.License != "" {
		if len(m.License) > MaxLicenseLength {
			problems = append(problems, fmt.Sprintf("license: at most %d characters", MaxLicenseLength))
		} else if ok, _ := spdxexp.ValidateLicenses([]string{m.License}); !ok {
			problems = append(problems, "license: not an SPDX license expression")
		}
		if m.SourceURL == "" {
			problems = append(problems, "source_url: required with a license")
		}
	}
	if len(m.Categories) > MaxCategories {
		problems = append(problems, fmt.Sprintf("categories: at most %d", MaxCategories))
	}
	for _, c := range m.Categories {
		if !c.Known() {
			problems = append(problems, fmt.Sprintf("categories: unknown category %q", c))
		}
	}
	if len(m.Screenshots) > MaxScreenshots {
		problems = append(problems, fmt.Sprintf("screenshots: at most %d", MaxScreenshots))
	}
	for n, s := range m.Screenshots {
		field := fmt.Sprintf("screenshots[%d]", n)
		if p := checkURL(s.URL, true, local); p != "" {
			problems = append(problems, field+".url: "+p)
		}
		problems = append(problems, s.Caption.check(field+".caption", false, MaxCaptionLength)...)
	}
	if m.Pricing != "" && !m.Pricing.Known() {
		problems = append(problems, fmt.Sprintf("pricing: unknown pricing %q", m.Pricing))
	}
	if len(m.DataLocations) > MaxDataLocations {
		problems = append(problems, fmt.Sprintf("data_location: at most %d", MaxDataLocations))
	}
	for _, c := range m.DataLocations {
		if !isCountry(c) {
			problems = append(problems, fmt.Sprintf("data_location: %q is not an ISO 3166-1 alpha-2 country code", c))
		}
	}
	return problems
}

// check tells what is wrong with the publisher.
func (p Publisher) check(local bool) []string {
	var problems []string
	switch n := utf8.RuneCountInString(p.Name); {
	case n == 0:
		problems = append(problems, "publisher.name: required")
	case n > MaxPublisherNameLength:
		problems = append(problems, fmt.Sprintf("publisher.name: at most %d characters", MaxPublisherNameLength))
	}
	if msg := checkEmail(p.Email, true); msg != "" {
		problems = append(problems, "publisher.email: "+msg)
	}
	if msg := checkURL(p.URL, false, local); msg != "" {
		problems = append(problems, "publisher.url: "+msg)
	}
	return problems
}

// check tells what is wrong with the support.
func (s Support) check(local bool) []string {
	if s.URL == "" && s.Email == "" {
		return []string{"support: a url or an email required"}
	}
	var problems []string
	if msg := checkURL(s.URL, false, local); msg != "" {
		problems = append(problems, "support.url: "+msg)
	}
	if msg := checkEmail(s.Email, false); msg != "" {
		problems = append(problems, "support.email: "+msg)
	}
	return problems
}

// checkEmail tells what is wrong with an email address: a bare address,
// without a display name.
func checkEmail(raw string, required bool) string {
	if raw == "" {
		if required {
			return "required"
		}
		return ""
	}
	if len(raw) > MaxEmailLength {
		return fmt.Sprintf("at most %d characters", MaxEmailLength)
	}
	if a, err := mail.ParseAddress(raw); err != nil || a.Address != raw {
		return "not an email address"
	}
	return ""
}

// isCountry tells whether code is an ISO 3166-1 alpha-2 country code.
func isCountry(code string) bool {
	if len(code) != 2 {
		return false
	}
	r, err := language.ParseRegion(code)
	return err == nil && r.String() == code && r.IsCountry() && r.ISO3() != "ZZZ"
}
