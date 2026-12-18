package workspacesettings

import (
	"context"
	"slices"
	"strings"

	"golang.org/x/net/idna"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// AuthCategory is the category of a workspace's sign-in settings.
const AuthCategory = "auth"

// AllowedEmailDomains lists the email domains of the people who can be
// members of the workspace, separated by commas ([FormatDomains]); empty
// allows all. Members whose email is in another domain are refused from
// then on.
const AllowedEmailDomains Key = AuthCategory + ".allowed_email_domains"

// EmailDomains returns the email domains a workspace allows
// ([AllowedEmailDomains]), in their stored (lowercase, ASCII) form; nil
// allows all.
func (i *Instance) EmailDomains(ctx context.Context, workspace types.IDV7) ([]string, error) {
	v, err := i.String(ctx, workspace, AllowedEmailDomains)
	if err != nil {
		return nil, err
	}
	return SplitDomains(v), nil
}

// EmailAllowed tells whether a workspace allows an email address
// ([AllowedEmailDomains]).
func (i *Instance) EmailAllowed(ctx context.Context, workspace types.IDV7, email string) (bool, error) {
	domains, err := i.EmailDomains(ctx, workspace)
	if err != nil {
		return false, err
	}
	return EmailDomainAllowed(domains, email), nil
}

// SplitDomains splits a stored [FormatDomains] value; nil when empty.
func SplitDomains(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

// EmailDomainAllowed tells whether an email address is in one of domains
// (stored form, as [Instance.EmailDomains] returns them); no domains allows
// all. The domain must match exactly: `example.com` does not allow
// `eu.example.com`.
func EmailDomainAllowed(domains []string, email string) bool {
	if len(domains) == 0 {
		return true
	}
	domain, ok := EmailDomain(email)
	return ok && slices.Contains(domains, domain)
}

// NormalizeDomain returns a domain name lowercase and in ASCII (punycode),
// refusing what is not a domain name of at least two labels.
func NormalizeDomain(d string) (string, bool) {
	ascii, err := domainProfile.ToASCII(strings.TrimSuffix(strings.TrimSpace(d), "."))
	if err != nil || !strings.Contains(ascii, ".") {
		return "", false
	}
	return strings.ToLower(ascii), true
}

// EmailDomain returns the domain of an email address, normalized as
// [NormalizeDomain] does.
func EmailDomain(email string) (string, bool) {
	_, domain, found := strings.CutLast(email, "@")
	if !found {
		return "", false
	}
	return NormalizeDomain(domain)
}

// maxAllowedEmailDomains is the most domains [AllowedEmailDomains] holds.
const maxAllowedEmailDomains = 100

// normalizeDomains accepts domains separated by commas, spaces or new
// lines, and stores them lowercase, in ASCII (punycode), sorted and without
// duplicates, separated by commas. Empty allows all.
func normalizeDomains(v string) (string, bool) {
	fields := strings.FieldsFunc(v, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == ';'
	})
	domains := make([]string, 0, len(fields))
	for _, f := range fields {
		d, ok := NormalizeDomain(strings.TrimPrefix(f, "@"))
		if !ok {
			return "", false
		}
		domains = append(domains, d)
	}
	slices.Sort(domains)
	domains = slices.Compact(domains)
	if len(domains) > maxAllowedEmailDomains {
		return "", false
	}
	return strings.Join(domains, ","), true
}

// domainProfile converts domain names as lookups do, also refusing empty
// labels and names too long for the DNS.
var domainProfile = idna.New(idna.MapForLookup(), idna.BidiRule(), idna.VerifyDNSLength(true))

func init() {
	if err := RegisterCategory(CategoryInfo{
		Key:   AuthCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Sign-in"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"How members sign in to the workspace, and who can be a member",
		),
	}); err != nil {
		panic(err)
	}
	if err := Register(RegisterParams{
		Key:       AllowedEmailDomains,
		Default:   "",
		Normalize: normalizeDomains,
		Format:    FormatDomains,
		Title:     i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Allowed email domains"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"Only people whose email address is in one of these domains can be members (e.g. example.com); empty allows all. Members in other domains can no longer sign in",
		),
	}); err != nil {
		panic(err)
	}
}
