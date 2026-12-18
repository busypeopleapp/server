package route

import (
	"context"
	"net/http"
)

// WorkspaceStates tells which workspace states a route still runs in,
// besides active. The workspace middleware enforces it on every route
// whose input needs a workspace.
type WorkspaceStates struct {
	// ReadOnly lets the route run in a read_only workspace even when it
	// writes: reading state (marking read, opening) or leaving with one's
	// data. Reads (GET, HEAD, OPTIONS) always run there.
	ReadOnly bool
	// Locked lets the route run in a locked workspace: only what members
	// need to leave with their data.
	Locked bool
}

const ctxWorkspaceStatesValue = ctxValueKey("workspace_states")

// WithAllowedInReadOnly lets a route that writes run in a read_only
// workspace. Keep it to the caller's own reading state and to what they
// need to leave with their data.
func WithAllowedInReadOnly() Option {
	return func(opts *Options) error {
		opts.WorkspaceStates.ReadOnly = true
		return nil
	}
}

// WithAllowedInLocked lets a route run in a locked workspace, and so in a
// read_only one too. Keep it to what members need to leave with their
// data, such as deleting it.
func WithAllowedInLocked() Option {
	return func(opts *Options) error {
		opts.WorkspaceStates.ReadOnly = true
		opts.WorkspaceStates.Locked = true
		return nil
	}
}

// WithWorkspaceStates returns a context carrying the workspace states a
// route runs in, for the workspace middleware.
func WithWorkspaceStates(ctx context.Context, states WorkspaceStates) context.Context {
	return context.WithValue(ctx, ctxWorkspaceStatesValue, states)
}

// GetWorkspaceStates returns the workspace states the route of the
// request runs in, besides active. Reads (GET, HEAD, OPTIONS) also run in
// read_only workspaces.
func GetWorkspaceStates(r *http.Request) WorkspaceStates {
	states, _ := r.Context().Value(ctxWorkspaceStatesValue).(WorkspaceStates)
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		states.ReadOnly = true
	}
	return states
}
