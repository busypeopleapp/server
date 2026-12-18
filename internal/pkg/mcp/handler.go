package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// RequestTimeout bounds an MCP request, its tool call included.
const RequestTimeout = 60 * time.Second

// ServeHTTP serves `/mcp/<slug>`: it authenticates the bearer token, checks
// the workspace, the user and that MCP is available there, then hands the
// request to the MCP server with the caller in its context.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	defer func() { RequestsTotal.Inc(sw.status) }()
	serveCORS(sw)
	if r.Method == http.MethodOptions {
		sw.WriteHeader(http.StatusNoContent)
		return
	}
	slug, ok := strings.CutPrefix(strings.TrimSuffix(r.URL.Path, "/"), Path+"/")
	if !ok || slug == "" || strings.Contains(slug, "/") {
		http.NotFound(sw, r)
		return
	}
	caller, err := h.authenticate(r.Context(), r, slug)
	if err != nil {
		h.writeAuthError(sw, slug, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), RequestTimeout)
	defer cancel()
	ctx = locale.WithID(WithCaller(ctx, caller), caller.User.Locale().Code())
	if caller.CanWrite() {
		h.full.ServeHTTP(sw, r.WithContext(ctx))
		return
	}
	h.read.ServeHTTP(sw, r.WithContext(ctx))
}

// authenticate finds the caller of a request: the grant of its bearer
// token, for this workspace, whose user is still an active member, with
// MCP available in the workspace.
func (h *Handler) authenticate(ctx context.Context, r *http.Request, slug string) (*Caller, error) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
		return nil, errNoToken
	}
	access, err := h.oauth.Authenticate(ctx, Resource, strings.TrimSpace(token))
	if err != nil {
		return nil, err
	}
	ws, err := h.workspaces.GetBySlug(ctx, slug)
	if errors.Is(err, workspaces.ErrNoSuchWorkspace) || (err == nil && ws.ID() != access.Grant.Workspace) {
		return nil, fmt.Errorf("%w: token of another workspace", oauth.ErrInvalidToken)
	}
	if err != nil {
		return nil, err
	}
	if err = h.oauth.RequireAvailable(ctx, Resource, ws.ID()); err != nil {
		return nil, err
	}
	u, err := h.users.Get(ctx, access.Grant.User)
	if err != nil {
		return nil, err
	}
	member, err := h.workspaces.IsMember(ctx, ws.ID(), u.ID())
	if err != nil {
		return nil, err
	}
	if !u.Active() || !member {
		return nil, fmt.Errorf("%w: not an active member of the workspace", errDenied)
	}
	if ws.State() == repository.WorkspaceStateLocked {
		return nil, errLocked
	}
	admin, err := h.workspaces.IsAdmin(ctx, ws.ID(), u.ID())
	if err != nil {
		return nil, err
	}
	return &Caller{Access: access, User: u, Workspace: ws, Admin: admin}, nil
}

// writeAuthError answers a request that could not be authenticated: 401
// with a challenge pointing to the resource metadata (RFC 9728) for a
// missing or invalid token, 403 when the user or the workspace may not use
// MCP, 500 (logged) otherwise.
func (h *Handler) writeAuthError(w http.ResponseWriter, slug string, err error) {
	spec, rerr := oauth.Resource(Resource)
	if rerr != nil {
		h.logger.Error("the mcp resource is not registered", zap.Error(rerr))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	challenge := fmt.Sprintf("Bearer resource_metadata=%q", h.metadata.ResourceMetadataURL(spec, slug))
	switch {
	case errors.Is(err, errNoToken):
		w.Header().Set("WWW-Authenticate", challenge)
		http.Error(w, "authentication required", http.StatusUnauthorized)
	case errors.Is(err, oauth.ErrInvalidToken):
		w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
	case errors.Is(err, oauth.ErrUnavailable):
		http.Error(w, "MCP is not available in this workspace: an admin turns it on in the workspace settings",
			http.StatusForbidden)
	case errors.Is(err, errLocked):
		http.Error(w, "this workspace is locked", http.StatusForbidden)
	case errors.Is(err, errDenied):
		http.Error(w, "the user is no longer an active member of this workspace", http.StatusForbidden)
	default:
		h.logger.Error("failed to authenticate an mcp request", zap.Error(err))
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

var (
	// errDenied is a request the server refuses to answer for the caller.
	errDenied = errors.New("denied")
	// errLocked is a request in a locked workspace: MCP is closed there.
	errLocked = errors.New("the workspace is locked")
	// errNoToken is a request without bearer token.
	errNoToken = errors.New("no bearer token")
)

// serveCORS lets browser-based clients call the MCP server from any
// origin: it takes no cookie, only bearer tokens.
func serveCORS(w http.ResponseWriter) {
	hdr := w.Header()
	hdr.Set("Access-Control-Allow-Origin", "*")
	hdr.Set("Access-Control-Allow-Methods", "POST, GET, DELETE, OPTIONS")
	hdr.Set("Access-Control-Allow-Headers",
		"Authorization, Content-Type, Accept, Mcp-Session-Id, MCP-Protocol-Version, Last-Event-ID")
	hdr.Set("Access-Control-Expose-Headers", "WWW-Authenticate, Mcp-Session-Id")
	hdr.Set("Access-Control-Max-Age", "86400")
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

// Flush flushes the response, for streamed answers.
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
