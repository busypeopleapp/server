// Package workspace holds the workspace middleware.
package workspace

import (
	"context"
	"net/http"

	"go.uber.org/fx"
	"go.uber.org/zap"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mfa"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

var (
	ctxWorkspaceValue = ctxValueKey("workspace")
)

type ctxValueKey string

// Module is the fx module for the workspace middleware.
var Module = fx.Module("middlewares/workspace",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*wsPkg.Instance),
			new(*workspacesettings.Instance),
			new(*mfa.Instance),
			new(*connections.Instance),
		),
	)),
	fx.Invoke(func(*Middleware) {}),
)

// Middleware is the workspace middleware.
type Middleware struct {
	auth        *authPkg.I
	connections Connections
	logger      *zap.Logger
	mfa         MFA
	ws          WS
	wsSettings  Settings
}

// New creates the workspace middleware. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(ws WS, wsSettings Settings, m MFA, c Connections, auth *authPkg.I, logger *zap.Logger) *Middleware {
	return &Middleware{
		auth:        auth,
		connections: c,
		logger:      log.ComponentLogger(logger, "middlewares", "workspace"),
		mfa:         m,
		ws:          ws,
		wsSettings:  wsSettings,
	}
}

// Middleware returns an HTTP middleware that extracts the workspace from request headers.
func (c *Middleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, ok := c.getWorkspaceFromRequest(w, r)
		if !ok {
			return
		}

		next.ServeHTTP(w, r.WithContext(WithWorkspace(r.Context(), ws)))
	})
}

// WithWorkspace returns a context with the given workspace set.
func WithWorkspace(ctx context.Context, ws wsPkg.Workspace) context.Context {
	return context.WithValue(ctx, ctxWorkspaceValue, ws)
}

// GetWorkspace returns the workspace from a context.
// Can be nil.
func GetWorkspace(ctx context.Context) wsPkg.Workspace {
	ws, ok := ctx.Value(ctxWorkspaceValue).(wsPkg.Workspace)
	if !ok {
		return nil
	}
	return ws
}
