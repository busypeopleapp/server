// Package oauthserver serves the OAuth 2.1 endpoints of each workspace, for
// the clients of its protected resources (the MCP server): the
// authorization server metadata (RFC 8414), the protected resource metadata
// (RFC 9728), dynamic client registration (RFC 7591), the authorization
// endpoint and the token endpoint. They speak OAuth (form posts, OAuth errors, redirects), not the
// REST API's JSON, so they are served outside its pipeline. See README.md.
package oauthserver

import (
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/workspaces"
)

const (
	// Path is where the authorization server of a workspace lives:
	// `/oauth/<slug>`, its issuer.
	Path = "/oauth"
	// MetadataPath serves the metadata of a workspace's authorization
	// server, in RFC 8414's path form: `/.well-known/oauth-authorization-server/oauth/<slug>`.
	MetadataPath = "/.well-known/oauth-authorization-server"
	// ResourceMetadataPath serves the metadata of a workspace's protected
	// resource, in RFC 9728's path form:
	// `/.well-known/oauth-protected-resource/mcp/<slug>`.
	ResourceMetadataPath = "/.well-known/oauth-protected-resource"
)

// The endpoints under `/oauth/<slug>`.
const (
	endpointAuthorize = "authorize"
	endpointToken     = "token"
	endpointRegister  = "register"
)

// Module is the fx module of the OAuth endpoints.
var Module = fx.Module("oauthserver",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*oauth.Instance), new(*integrations.Instance), new(*workspaces.Instance)),
	)),
	fx.Invoke(register),
)

// Handler serves the OAuth endpoints.
type Handler struct {
	oauth        OAuth
	integrations Integrations
	workspaces   Workspaces
	cache        cachestore.Storer
	publicURL    string
	logger       *zap.Logger
}

// New creates the OAuth endpoints. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	o OAuth,
	in Integrations,
	w Workspaces,
	cache cachestore.Storer,
	cfg rest.Config,
	logger *zap.Logger,
) *Handler {
	return &Handler{
		oauth:        o,
		integrations: in,
		workspaces:   w,
		cache:        cache,
		publicURL:    strings.TrimSuffix(cfg.PublicURL, "/"),
		logger:       log.ComponentLogger(logger, "oauthserver"),
	}
}

// Issuer is the issuer of a workspace's authorization server.
func (h *Handler) Issuer(slug string) string {
	return h.publicURL + Path + "/" + slug
}

// ResourceURL is the URL of a registered resource of a workspace, the
// `resource` its tokens are for (RFC 8707).
func (h *Handler) ResourceURL(r oauth.ResourceSpec, slug string) string {
	return h.publicURL + r.Path + "/" + slug
}

// ResourceMetadataURL is the URL of the metadata of a registered resource
// of a workspace, for the resource's `WWW-Authenticate` challenge (RFC
// 9728 §5.1).
func (h *Handler) ResourceMetadataURL(r oauth.ResourceSpec, slug string) string {
	return h.publicURL + ResourceMetadataPath + r.Path + "/" + slug
}

// register serves the endpoints from the API server, outside its REST
// pipeline. Under `/oauth`, only `/oauth/<slug>/{authorize,token,register}`
// are taken: `/oauth/requests`, `/oauth/grants` and `/oauth/clients` are
// REST routes.
func register(h *Handler, server *rest.Server) {
	server.AddRawPrefix(MetadataPath, h)
	server.AddRawPrefix(ResourceMetadataPath, h)
	server.AddRawMatch(func(path string) bool {
		_, _, ok := splitEndpoint(path)
		return ok
	}, h)
}

// splitEndpoint splits `/oauth/<slug>/<endpoint>`.
func splitEndpoint(path string) (string, string, bool) {
	rest, ok := strings.CutPrefix(path, Path+"/")
	if !ok {
		return "", "", false
	}
	slug, endpoint, ok := strings.Cut(rest, "/")
	if !ok || slug == "" {
		return "", "", false
	}
	switch endpoint {
	case endpointAuthorize, endpointToken, endpointRegister:
		return slug, endpoint, true
	default:
		return "", "", false
	}
}
