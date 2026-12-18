package oauthserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Grant types of the token endpoint.
const (
	grantAuthorizationCode = "authorization_code"
	grantRefreshToken      = "refresh_token"
	// grantClientCredentials is the grant of integrations: their id and
	// secret, no user involved.
	grantClientCredentials = "client_credentials"
	// paramScope is the scope parameter and field of the requests and
	// answers.
	paramScope = "scope"
)

// Limits of the endpoints.
const (
	maxBodySize = 64 << 10
	// MaxRegistrationsPerHour bounds the dynamic registrations from one
	// address.
	MaxRegistrationsPerHour = 20
)

// Metadata is the metadata of a workspace's authorization server (RFC
// 8414), with Client ID Metadata Document support.
type Metadata struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	ScopesSupported                   []string `json:"scopes_supported"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	ResponseModesSupported            []string `json:"response_modes_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
	ClientIDMetadataDocumentSupported bool     `json:"client_id_metadata_document_supported"`
	AuthorizationResponseIssSupported bool     `json:"authorization_response_iss_parameter_supported"`
}

// ServeHTTP serves the OAuth endpoints, and counts them.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	endpoint := h.serve(sw, r)
	RequestsTotal.Inc(endpoint, sw.status)
}

// serve routes a request; it returns the endpoint's name.
func (h *Handler) serve(w http.ResponseWriter, r *http.Request) string {
	if slug, ok := strings.CutPrefix(r.URL.Path, MetadataPath+Path+"/"); ok && !strings.Contains(slug, "/") {
		h.serveCORS(w, r, http.MethodGet, func() { h.serveMetadata(w, r, slug) })
		return "metadata"
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, ResourceMetadataPath); ok {
		h.serveCORS(w, r, http.MethodGet, func() { h.serveResourceMetadata(w, r, rest) })
		return "resource_metadata"
	}
	slug, endpoint, ok := splitEndpoint(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return "unknown"
	}
	switch endpoint {
	case endpointAuthorize:
		h.serveAuthorize(w, r, slug)
	case endpointToken:
		h.serveCORS(w, r, http.MethodPost, func() { h.serveToken(w, r, slug) })
	default:
		h.serveCORS(w, r, http.MethodPost, func() { h.serveRegister(w, r, slug) })
	}
	return endpoint
}

// serveCORS lets browser-based clients call an endpoint from any origin:
// it takes no cookie, and answers preflights.
func (h *Handler) serveCORS(w http.ResponseWriter, r *http.Request, method string, serve func()) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", method+", OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != method {
		w.Header().Set("Allow", method+", OPTIONS")
		writeOAuthError(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
		return
	}
	serve()
}

// serveMetadata answers the metadata of a workspace's authorization server.
func (h *Handler) serveMetadata(w http.ResponseWriter, r *http.Request, slug string) {
	if _, ok := h.workspace(w, r, slug); !ok {
		return
	}
	issuer := h.Issuer(slug)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, http.StatusOK, Metadata{
		Issuer:                            issuer,
		AuthorizationEndpoint:             issuer + "/" + endpointAuthorize,
		TokenEndpoint:                     issuer + "/" + endpointToken,
		RegistrationEndpoint:              issuer + "/" + endpointRegister,
		ScopesSupported:                   scopeStrings(oauth.AllScopes()),
		ResponseTypesSupported:            []string{"code"},
		ResponseModesSupported:            []string{"query"},
		GrantTypesSupported:               []string{grantAuthorizationCode, grantRefreshToken, grantClientCredentials},
		TokenEndpointAuthMethodsSupported: oauth.AuthMethods,
		CodeChallengeMethodsSupported:     []string{"S256"},
		ClientIDMetadataDocumentSupported: true,
		AuthorizationResponseIssSupported: true,
	})
}

// serveRegister registers a client (RFC 7591).
func (h *Handler) serveRegister(w http.ResponseWriter, r *http.Request, slug string) {
	if _, ok := h.workspace(w, r, slug); !ok {
		return
	}
	addr := remoteaddr.Get(r.Context())
	ip := addr.String()
	if h.cache.Incr(r.Context(), "oauth:register:"+ip, time.Hour) > MaxRegistrationsPerHour {
		w.Header().Set("Retry-After", "3600")
		writeOAuthError(w, http.StatusTooManyRequests, "temporarily_unavailable", "too many client registrations")
		return
	}
	var params oauth.RegisterParams
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBodySize)).Decode(&params); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "the body is not JSON client metadata")
		return
	}
	c, secret, err := h.oauth.RegisterClient(r.Context(), params)
	if err != nil {
		h.writeError(w, err)
		return
	}
	out := map[string]any{
		"client_id":                  c.ClientID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"token_endpoint_auth_method": c.AuthMethod,
		"grant_types":                []string{grantAuthorizationCode, grantRefreshToken},
		"response_types":             []string{"code"},
		paramScope:                   oauth.FormatScopes(oauth.AllScopes()),
	}
	if c.URI != "" {
		out["client_uri"] = c.URI
	}
	if c.LogoURI != "" {
		out["logo_uri"] = c.LogoURI
	}
	if secret != "" {
		out["client_secret"] = secret
		out["client_secret_expires_at"] = 0
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, out)
}

// serveAuthorize checks an authorization request and sends the browser to
// the consent page, on the workspace's subdomain. A request whose client or
// redirect URI is wrong is refused here, never sent to the redirect URI.
func (h *Handler) serveAuthorize(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writePage(w, http.StatusMethodNotAllowed, "This address is opened by your AI app, in the browser.")
		return
	}
	ws, err := h.workspaces.GetBySlug(r.Context(), slug)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		writePage(w, http.StatusNotFound, "This workspace does not exist. Check the MCP address in your AI app.")
		return
	}
	if err != nil {
		h.logger.Error("failed to get a workspace by slug", zap.Error(err))
		writePage(w, http.StatusInternalServerError, "Something went wrong. Try again later.")
		return
	}
	q := r.URL.Query()
	issuer := h.Issuer(slug)
	// An unknown resource is checked by Authorize (as ""), after the client
	// and its redirect URI: never redirect to an unchecked one.
	resource, resourceErr := h.resolveResource(q.Get("resource"), slug, true)
	req, _, err := h.oauth.Authorize(r.Context(), h.authorizeParams(q, ws.ID(), resource, issuer))
	if errors.Is(err, oauth.ErrInvalidTarget) && resourceErr != nil {
		err = resourceErr
	}
	switch {
	case errors.Is(err, oauth.ErrInvalidClient):
		writePage(w, http.StatusBadRequest, "Your AI app could not be recognized: "+err.Error())
		return
	case errors.Is(err, oauth.ErrInvalidRedirectURI):
		writePage(w, http.StatusBadRequest, "Your AI app asked to send you back to an address it did not register.")
		return
	case err != nil && oauth.ErrorCode(err) == "server_error":
		h.logger.Error("failed to start an authorization", zap.Error(err))
		writePage(w, http.StatusInternalServerError, "Something went wrong. Try again later.")
		return
	case err != nil:
		h.redirectError(w, r, q.Get("redirect_uri"), q.Get("state"), issuer, err)
		return
	}
	consent, err := h.oauth.ConsentURL(r.Context(), req)
	if err != nil {
		h.logger.Error("failed to build the consent URL", zap.Error(err))
		writePage(w, http.StatusInternalServerError, "Something went wrong. Try again later.")
		return
	}
	http.Redirect(w, r, consent, http.StatusFound) //nolint:gosec // G710: our own consent page
}

// serveToken issues tokens, for an authorization code or a refresh token.
func (h *Handler) serveToken(w http.ResponseWriter, r *http.Request, slug string) {
	ws, ok := h.workspace(w, r, slug)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "the body is not a form")
		return
	}
	f := r.PostForm
	clientID, secret, basic := clientCredentials(r)
	if f.Get("grant_type") == grantClientCredentials {
		h.serveIntegrationToken(w, r, ws, clientID, secret, basic)
		return
	}
	resource, err := h.resolveResource(f.Get("resource"), slug, false)
	if err != nil {
		h.writeError(w, err)
		return
	}
	var tokens oauth.Tokens
	switch f.Get("grant_type") {
	case grantAuthorizationCode:
		tokens, err = h.oauth.Exchange(r.Context(), oauth.ExchangeParams{
			Workspace: ws, Code: f.Get("code"), RedirectURI: f.Get("redirect_uri"), ClientID: clientID,
			ClientSecret: secret, CodeVerifier: f.Get("code_verifier"), Resource: resource,
		})
	case grantRefreshToken:
		tokens, err = h.oauth.Refresh(r.Context(), oauth.RefreshParams{
			Workspace: ws, RefreshToken: f.Get("refresh_token"), ClientID: clientID, ClientSecret: secret,
			Scope: f.Get(paramScope), Resource: resource,
		})
	default:
		err = oauth.ErrUnsupportedGrantType
	}
	if err != nil {
		if basic && errors.Is(err, oauth.ErrInvalidClient) {
			w.Header().Set("WWW-Authenticate", `Basic realm="oauth"`)
		}
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  tokens.AccessToken,
		"token_type":    "Bearer",
		"expires_in":    int64(tokens.ExpiresIn.Seconds()),
		"refresh_token": tokens.RefreshToken,
		paramScope:      oauth.FormatScopes(tokens.Scopes),
	})
}

// serveIntegrationToken issues an integration's access token, for its
// client credentials: its id and secret. There is no refresh token: it
// asks again when the token expires.
func (h *Handler) serveIntegrationToken(
	w http.ResponseWriter,
	r *http.Request,
	ws types.IDV7,
	clientID, secret string,
	basic bool,
) {
	token, err := h.integrations.IssueToken(r.Context(), ws, clientID, secret)
	switch {
	case errors.Is(err, integrations.ErrInvalidClient):
		if basic {
			w.Header().Set("WWW-Authenticate", `Basic realm="oauth"`)
		}
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown integration or wrong secret")
		return
	case errors.Is(err, integrations.ErrUnavailable):
		writeOAuthError(w, http.StatusBadRequest, "unauthorized_client", err.Error())
		return
	case err != nil:
		h.logger.Error("failed to issue an integration token", zap.Error(err))
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}
	scopes := make([]string, len(token.Scopes))
	for n, s := range token.Scopes {
		scopes[n] = string(s)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": token.AccessToken,
		"token_type":   "Bearer",
		"expires_in":   int64(token.ExpiresIn.Seconds()),
		paramScope:     strings.Join(scopes, " "),
	})
}

// authorizeParams reads an authorization request.
func (h *Handler) authorizeParams(q url.Values, ws types.IDV7, resource, issuer string) oauth.AuthorizeParams {
	return oauth.AuthorizeParams{
		Workspace:           ws,
		ResponseType:        q.Get("response_type"),
		ClientID:            q.Get("client_id"),
		RedirectURI:         q.Get("redirect_uri"),
		Scope:               q.Get(paramScope),
		State:               q.Get("state"),
		CodeChallenge:       q.Get("code_challenge"),
		CodeChallengeMethod: q.Get("code_challenge_method"),
		Resource:            resource,
		Issuer:              issuer,
	}
}

// workspace returns the workspace of a slug, or answers 404.
func (h *Handler) workspace(w http.ResponseWriter, r *http.Request, slug string) (types.IDV7, bool) {
	ws, err := h.workspaces.GetBySlug(r.Context(), slug)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) {
		writeOAuthError(w, http.StatusNotFound, "invalid_request", "no such workspace")
		return types.IDV7{}, false
	}
	if err != nil {
		h.logger.Error("failed to get a workspace by slug", zap.Error(err))
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
		return types.IDV7{}, false
	}
	return ws.ID(), true
}

// writeError answers an OAuth error: 401 for a client that failed to
// authenticate, 500 (logged) for anything unexpected, 400 otherwise.
func (h *Handler) writeError(w http.ResponseWriter, err error) {
	code := oauth.ErrorCode(err)
	switch code {
	case "server_error":
		h.logger.Error("oauth endpoint failed", zap.Error(err))
		writeOAuthError(w, http.StatusInternalServerError, code, "")
	case "invalid_client":
		writeOAuthError(w, http.StatusUnauthorized, code, err.Error())
	case "temporarily_unavailable":
		writeOAuthError(w, http.StatusTooManyRequests, code, err.Error())
	default:
		writeOAuthError(w, http.StatusBadRequest, code, err.Error())
	}
}

// redirectError sends an authorization error back to the client.
func (h *Handler) redirectError(w http.ResponseWriter, r *http.Request, redirectURI, state, issuer string, err error) {
	u, perr := url.Parse(redirectURI)
	if perr != nil {
		writePage(w, http.StatusBadRequest, "Your AI app sent an invalid request.")
		return
	}
	q := u.Query()
	q.Set("error", oauth.ErrorCode(err))
	q.Set("error_description", err.Error())
	q.Set("iss", issuer)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound) //nolint:gosec // G710: a redirect URI the client registered
}

// clientCredentials reads the client's id and secret: HTTP Basic (RFC 6749
// §2.3.1, form-encoded) or the form.
func clientCredentials(r *http.Request) (string, string, bool) {
	if id, secret, ok := r.BasicAuth(); ok {
		uid, err1 := url.QueryUnescape(id)
		usecret, err2 := url.QueryUnescape(secret)
		if err1 == nil && err2 == nil {
			return uid, usecret, true
		}
		return id, secret, true
	}
	return r.PostForm.Get("client_id"), r.PostForm.Get("client_secret"), false
}

// writeOAuthError writes an OAuth error body.
func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	body := map[string]string{"error": code}
	if description != "" {
		body["error_description"] = description
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, body)
}

// writeJSON writes a JSON body.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writePage tells the user, in the browser, why the authorization stopped.
func writePage(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>BusyPeople</title>`+
		`<meta name="viewport" content="width=device-width, initial-scale=1"></head>`+
		`<body style="font-family:system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem">`+
		`<h1 style="font-size:1.25rem">Connecting your AI app stopped</h1><p>%s</p></body></html>`,
		html.EscapeString(message))
}

// statusWriter records the status written.
type statusWriter struct {
	http.ResponseWriter

	status int
}

// WriteHeader records the status.
func (s *statusWriter) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}
