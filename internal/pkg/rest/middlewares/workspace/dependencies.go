package workspace

import (
	"context"

	"github.com/jackc/pgx/v5"

	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// WS is the subset of the workspaces handler used by the workspace middleware.
type WS interface {
	// Get retrieves a workspace by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (wsPkg.Workspace, error)
}

// MFA tells whether a workspace requires a second factor.
type MFA interface {
	// Required tells whether sessions in the workspace must have passed a
	// second factor.
	Required(ctx context.Context, workspace types.IDV7) (bool, error)
}

// Connections tells whether the sessions of a workspace's identity
// providers, and of passwords, still work.
type Connections interface {
	// MethodAllowed tells whether the sessions of a connection's method
	// (`oidc:<id>`, `saml:<id>`) still work in a workspace.
	MethodAllowed(ctx context.Context, workspace types.IDV7, method string) (bool, error)
	// PasswordAllowed tells whether a workspace lets its members sign in
	// with their password.
	PasswordAllowed(ctx context.Context, workspace types.IDV7) (bool, error)
}

// Settings tells which email domains a workspace allows.
type Settings interface {
	// EmailDomains returns the email domains the workspace allows, nil
	// allowing all.
	EmailDomains(ctx context.Context, workspace types.IDV7) ([]string, error)
	// Bool returns a bool setting of the workspace: whether it allows a
	// sign-in method.
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}
