package signin

import (
	"slices"
	"strings"
)

// The social sign-in providers.
const (
	// ProviderGoogle signs in with a Google account (OIDC).
	ProviderGoogle = "google"
	// ProviderApple signs in with an Apple Account (OIDC, form_post).
	ProviderApple = "apple"
	// ProviderMicrosoft signs in with a Microsoft account, personal or work
	// (OIDC, common endpoint).
	ProviderMicrosoft = "microsoft"
	// ProviderLinkedIn signs in with a LinkedIn account (OIDC).
	ProviderLinkedIn = "linkedin"
	// ProviderGitHub signs in with a GitHub account (OAuth 2).
	ProviderGitHub = "github"
)

// Providers are the social sign-in providers, in display order.
var Providers = []string{ProviderGoogle, ProviderApple, ProviderMicrosoft, ProviderLinkedIn, ProviderGitHub}

// Endpoints are where the providers live. [DefaultEndpoints] are the real
// ones; tests point them at fake providers.
type Endpoints struct {
	Google    OIDCEndpoint
	Apple     OIDCEndpoint
	Microsoft OIDCEndpoint
	LinkedIn  OIDCEndpoint
	GitHub    GitHubEndpoint
}

// OIDCEndpoint is an OpenID Connect provider.
type OIDCEndpoint struct {
	// Issuer is the iss of its ID tokens. For Microsoft, whose issuer
	// names the account's tenant, it holds `{tenantid}`.
	Issuer   string
	AuthURL  string
	TokenURL string
	JWKSURL  string
}

// GitHubEndpoint is GitHub's OAuth 2 and API.
type GitHubEndpoint struct {
	AuthURL  string
	TokenURL string
	APIURL   string
}

// Identity is who a provider says signed in.
type Identity struct {
	Provider string
	// Subject is the account's identifier at the provider: an identity is
	// found by it, never by its email.
	Subject string
	Email   string
	// EmailTrusted tells that the provider vouches for the email, so that
	// a first sign-in may link the identity to the account of that email.
	EmailTrusted bool
	// MFA tells that the provider already checked a second factor.
	MFA bool
	// RefreshToken is the encrypted refresh token a connection gave, to
	// check its sessions again later.
	RefreshToken string
}

// DefaultEndpoints are the providers' real endpoints.
func DefaultEndpoints() Endpoints {
	return Endpoints{
		Google: OIDCEndpoint{ //nolint:gosec // G101: public endpoints, no secret
			Issuer:   "https://accounts.google.com",
			AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL: "https://oauth2.googleapis.com/token",
			JWKSURL:  "https://www.googleapis.com/oauth2/v3/certs",
		},
		Apple: OIDCEndpoint{ //nolint:gosec // G101: public endpoints, no secret
			Issuer:   "https://appleid.apple.com",
			AuthURL:  "https://appleid.apple.com/auth/authorize",
			TokenURL: "https://appleid.apple.com/auth/token",
			JWKSURL:  "https://appleid.apple.com/auth/keys",
		},
		Microsoft: OIDCEndpoint{ //nolint:gosec // G101: public endpoints, no secret
			Issuer:   "https://login.microsoftonline.com/{tenantid}/v2.0",
			AuthURL:  "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
			TokenURL: "https://login.microsoftonline.com/common/oauth2/v2.0/token",
			JWKSURL:  "https://login.microsoftonline.com/common/discovery/v2.0/keys",
		},
		LinkedIn: OIDCEndpoint{ //nolint:gosec // G101: public endpoints, no secret
			Issuer:   "https://www.linkedin.com/oauth",
			AuthURL:  "https://www.linkedin.com/oauth/v2/authorization",
			TokenURL: "https://www.linkedin.com/oauth/v2/accessToken",
			JWKSURL:  "https://www.linkedin.com/oauth/openid/jwks",
		},
		GitHub: GitHubEndpoint{ //nolint:gosec // G101: public endpoints, no secret
			AuthURL:  "https://github.com/login/oauth/authorize",
			TokenURL: "https://github.com/login/oauth/access_token",
			APIURL:   "https://api.github.com",
		},
	}
}

// KnownProvider tells whether p is a social sign-in provider.
func KnownProvider(p string) bool {
	return slices.Contains(Providers, p)
}

// ProviderName is the name of a provider, as its sign-in button shows it.
func ProviderName(p string) string {
	switch p {
	case ProviderGoogle:
		return "Google"
	case ProviderApple:
		return "Apple"
	case ProviderMicrosoft:
		return "Microsoft"
	case ProviderLinkedIn:
		return "LinkedIn"
	case ProviderGitHub:
		return "GitHub"
	}
	return p
}

// appleRelay is the domain of Apple's private relay addresses, which match
// no account.
const appleRelay = "@privaterelay.appleid.com"

// claims are the claims of an ID token the providers use.
type claims struct {
	Subject       string   `json:"sub"`
	Email         string   `json:"email"`
	EmailVerified flag     `json:"email_verified"`
	Nonce         string   `json:"nonce"`
	AMR           []string `json:"amr"`
	TenantID      string   `json:"tid"`
	Issuer        string   `json:"iss"`
	// DomainOwnerVerified is Microsoft's xms_edov: the email's domain
	// owner verified it.
	DomainOwnerVerified flag `json:"xms_edov"`
}

// identity is who the claims of an ID token of provider name, under its
// rules for trusting the email.
func (c *claims) identity(provider string) Identity {
	id := Identity{
		Provider: provider,
		Subject:  c.Subject,
		Email:    strings.ToLower(strings.TrimSpace(c.Email)),
	}
	switch provider {
	case ProviderGoogle, ProviderLinkedIn:
		id.EmailTrusted = bool(c.EmailVerified)
	case ProviderApple:
		// Two-factor authentication is on for every Apple Account.
		id.EmailTrusted = bool(c.EmailVerified) && !strings.HasSuffix(id.Email, appleRelay)
		id.MFA = true
	case ProviderMicrosoft:
		// Only a domain owner's verification counts, against nOAuth: the
		// email claim of an Entra ID account is whatever its admin typed.
		id.EmailTrusted = bool(c.DomainOwnerVerified)
		id.MFA = slices.Contains(c.AMR, "mfa")
	}
	if id.Email == "" {
		id.EmailTrusted = false
	}
	return id
}

// flag is a boolean claim, which some providers send as a string.
type flag bool

// UnmarshalJSON reads true, "true" or "1" as true.
func (f *flag) UnmarshalJSON(b []byte) error {
	switch strings.Trim(string(b), `"`) {
	case "true", "1":
		*f = true
	default:
		*f = false
	}
	return nil
}
