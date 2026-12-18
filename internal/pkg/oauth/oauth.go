package oauth

import (
	"errors"
	"slices"
	"strings"
	"time"

	"busypeople.tech/server/pkg/types"
)

// Scope is what a client may do with a resource, as the user: the
// resources declare theirs ([ResourceSpec.Scopes]).
type Scope string

// The schemes: client metadata documents and their URLs use https; http
// is for loopback redirect URIs and local fetchers.
const (
	schemeHTTPS = "https"
	schemeHTTP  = "http"
)

// Client authentication methods at the token endpoint.
const (
	// AuthNone is a public client: PKCE only, no secret.
	AuthNone = "none"
	// AuthSecretPost sends its secret in the form.
	AuthSecretPost = "client_secret_post"
	// AuthSecretBasic sends its secret with HTTP Basic.
	AuthSecretBasic = "client_secret_basic"
)

// AuthMethods lists the supported client authentication methods.
var AuthMethods = []string{AuthNone, AuthSecretPost, AuthSecretBasic}

// Reasons a resource is unavailable in a workspace
// ([Availability.Reason]).
const (
	// ReasonPlan is a plan without the resource's [ResourceSpec.Feature].
	ReasonPlan = "plan"
	// ReasonDisabled is the resource's [ResourceSpec.Setting] off.
	ReasonDisabled = "disabled"
)

// Call outcomes ([CallParams.Outcome]).
const (
	OutcomeOK          = "ok"
	OutcomeError       = "error"
	OutcomeDenied      = "denied"
	OutcomeRateLimited = "rate_limited"
)

// Errors. They follow RFC 6749's error codes where the endpoints answer
// one ([ErrorCode]).
var (
	// ErrInvalidRequest is a request missing or misusing a parameter.
	ErrInvalidRequest = errors.New("invalid request")
	// ErrInvalidClient is an unknown client, a wrong secret or an invalid
	// client metadata document.
	ErrInvalidClient = errors.New("invalid client")
	// ErrInvalidRedirectURI is a redirect URI the client did not register.
	ErrInvalidRedirectURI = errors.New("invalid redirect uri")
	// ErrInvalidClientMetadata is a registration with invalid metadata.
	ErrInvalidClientMetadata = errors.New("invalid client metadata")
	// ErrInvalidScope is a scope the server does not know, or more than
	// granted.
	ErrInvalidScope = errors.New("invalid scope")
	// ErrInvalidGrant is an unknown, expired or used code or refresh token,
	// or one given to another client or workspace.
	ErrInvalidGrant = errors.New("invalid grant")
	// ErrUnsupportedResponseType is a response type other than `code`.
	ErrUnsupportedResponseType = errors.New("unsupported response type")
	// ErrUnsupportedGrantType is a grant type other than
	// `authorization_code` and `refresh_token`.
	ErrUnsupportedGrantType = errors.New("unsupported grant type")
	// ErrInvalidToken is an unknown or expired access token.
	ErrInvalidToken = errors.New("invalid token")
	// ErrNoSuchRequest is an authorization request that does not exist, or
	// expired.
	ErrNoSuchRequest = errors.New("no such authorization request")
	// ErrRequestAnswered is an authorization request already answered.
	ErrRequestAnswered = errors.New("authorization request already answered")
	// ErrOtherWorkspace is an authorization request of another workspace.
	ErrOtherWorkspace = errors.New("authorization request of another workspace")
	// ErrUnavailable is a resource off in the workspace: its plan leaves
	// it out, or its admins turned it off.
	ErrUnavailable = errors.New("resource unavailable in this workspace")
	// ErrNotMember is a user no longer active, or no longer an active
	// member of the workspace.
	ErrNotMember = errors.New("not an active member of the workspace")
	// ErrNoSuchGrant is a grant the user does not have in the workspace.
	ErrNoSuchGrant = errors.New("no such grant")
	// ErrInvalidTarget is a `resource` parameter that names no registered
	// resource of the workspace (RFC 8707).
	ErrInvalidTarget = errors.New("invalid target")
	// ErrTooManyRegistrations is a client registering too many clients.
	ErrTooManyRegistrations = errors.New("too many client registrations")
	// ErrNoLogo is a client without a usable logo.
	ErrNoLogo = errors.New("no logo")
)

// Client is an OAuth client: an app such as an MCP client.
type Client struct {
	ID types.IDV7
	// ClientID is what the client sends: an id from dynamic registration,
	// or the URL of its metadata document.
	ClientID         string
	MetadataDocument bool
	AuthMethod       string
	Name             string
	URI              string
	// LogoURI is the logo the client registered: never shown as such, the
	// API fetches it and serves its copy ([Instance.ClientLogo]).
	LogoURI      string
	RedirectURIs []string
	CreatedAt    time.Time
	// LogoHash is the hash of the copy of the client's logo the API serves,
	// empty when it has none. Only [Instance.Request] and [Instance.Grants]
	// set it.
	LogoHash string
}

// Grant lets a client act on a resource of a workspace for a user, within
// scopes.
type Grant struct {
	ID         types.IDV7
	Client     types.IDV7
	User       types.IDV7
	Workspace  types.IDV7
	Resource   string
	Scopes     []Scope
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// Has reports whether a grant (or access) has a scope.
func Has(scopes []Scope, s Scope) bool {
	return slices.Contains(scopes, s)
}

// FormatScopes writes scopes as a space-separated list.
func FormatScopes(scopes []Scope) string {
	parts := make([]string, len(scopes))
	for i, s := range scopes {
		parts[i] = string(s)
	}
	return strings.Join(parts, " ")
}

// ErrorCode returns the RFC 6749 error code of an error, `server_error`
// for any other.
func ErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrInvalidRequest), errors.Is(err, ErrInvalidRedirectURI):
		return "invalid_request"
	case errors.Is(err, ErrInvalidClient):
		return "invalid_client"
	case errors.Is(err, ErrInvalidClientMetadata):
		return "invalid_client_metadata"
	case errors.Is(err, ErrInvalidScope):
		return "invalid_scope"
	case errors.Is(err, ErrInvalidTarget):
		return "invalid_target"
	case errors.Is(err, ErrInvalidGrant), errors.Is(err, ErrUnavailable), errors.Is(err, ErrNotMember):
		return "invalid_grant"
	case errors.Is(err, ErrUnsupportedResponseType):
		return "unsupported_response_type"
	case errors.Is(err, ErrUnsupportedGrantType):
		return "unsupported_grant_type"
	case errors.Is(err, ErrTooManyRegistrations):
		return "temporarily_unavailable"
	default:
		return "server_error"
	}
}

// toScopes converts stored scopes.
func toScopes(s []string) []Scope {
	out := make([]Scope, len(s))
	for i, v := range s {
		out[i] = Scope(v)
	}
	return out
}

// fromScopes converts scopes to store them.
func fromScopes(s []Scope) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = string(v)
	}
	return out
}
