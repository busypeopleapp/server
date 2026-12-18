package mcp

import (
	"context"

	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// Caller is who calls the MCP server: the user of a grant, an active
// member of its workspace, through its client.
type Caller struct {
	Access    oauth.Access
	User      users.User
	Workspace workspaces.Workspace
	// Admin tells whether the user is an admin of the workspace.
	Admin bool
}

type callerKey struct{}

// WithCaller returns a context carrying the caller, for the tools.
func WithCaller(ctx context.Context, c *Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// CallerFrom returns the caller of a context, if any.
func CallerFrom(ctx context.Context) (*Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(*Caller)
	return c, ok && c != nil
}

// CanWrite tells whether the caller's grant lets it change things.
func (c *Caller) CanWrite() bool {
	return oauth.Has(c.Access.Scopes, ScopeWrite)
}

// CanInvite tells whether the caller's grant lets it invite people from
// outside the workspace by email.
func (c *Caller) CanInvite() bool {
	return c.CanWrite() && oauth.Has(c.Access.Scopes, ScopeInvite)
}
