package oauthserver

import (
	"fmt"
	"net/http"
	"strings"

	"busypeople.tech/server/internal/pkg/oauth"
)

// ResourceMetadata is the metadata of a workspace's protected resource
// (RFC 9728), which tells a client its authorization server.
type ResourceMetadata struct {
	Resource               string   `json:"resource"`
	AuthorizationServers   []string `json:"authorization_servers"`
	ScopesSupported        []string `json:"scopes_supported"`
	BearerMethodsSupported []string `json:"bearer_methods_supported"`
}

// serveResourceMetadata answers the metadata of a registered resource of a
// workspace, from `<resource path>/<slug>`.
func (h *Handler) serveResourceMetadata(w http.ResponseWriter, r *http.Request, rest string) {
	path, slug, ok := cutLast(rest)
	spec, found := resourceByPath(path)
	if !ok || !found {
		writeOAuthError(w, http.StatusNotFound, "invalid_request", "no such resource")
		return
	}
	if _, ok = h.workspace(w, r, slug); !ok {
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, http.StatusOK, ResourceMetadata{
		Resource:               h.ResourceURL(spec, slug),
		AuthorizationServers:   []string{h.Issuer(slug)},
		ScopesSupported:        scopeStrings(spec.Scopes),
		BearerMethodsSupported: []string{"header"},
	})
}

// resolveResource finds the registered resource a `resource` parameter
// (RFC 8707) names: the URL of one of the workspace's. Without it, the
// authorization endpoint takes the only resource registered (a client
// that does not send it), the token endpoint none ("").
func (h *Handler) resolveResource(raw, slug string, authorize bool) (string, error) {
	if raw == "" {
		resources := oauth.Resources()
		if authorize && len(resources) == 1 {
			return resources[0].Name, nil
		}
		if authorize {
			return "", fmt.Errorf("%w: resource is required", oauth.ErrInvalidTarget)
		}
		return "", nil
	}
	raw = strings.TrimSuffix(raw, "/")
	for _, r := range oauth.Resources() {
		if raw == h.ResourceURL(r, slug) {
			return r.Name, nil
		}
	}
	return "", fmt.Errorf("%w: %s is not a resource of this workspace", oauth.ErrInvalidTarget, raw)
}

// resourceByPath returns the registered resource served at a path.
func resourceByPath(path string) (oauth.ResourceSpec, bool) {
	for _, r := range oauth.Resources() {
		if r.Path == path {
			return r, true
		}
	}
	return oauth.ResourceSpec{}, false
}

// cutLast splits `<path>/<slug>` at its last slash.
func cutLast(s string) (string, string, bool) {
	i := strings.LastIndex(s, "/")
	if i <= 0 || i == len(s)-1 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// scopeStrings converts scopes.
func scopeStrings(scopes []oauth.Scope) []string {
	out := make([]string, len(scopes))
	for i, s := range scopes {
		out[i] = string(s)
	}
	return out
}
