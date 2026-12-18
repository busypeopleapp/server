package auth

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// Auth is the subset of the auth handler used by the auth middleware.
type Auth interface {
	// ParseToken validates a bearer token and returns its session.
	ParseToken(ctx context.Context, tokenStr string) (*repository.Session, error)
}

// Integrations is the subset of the integrations handler used by the auth
// middleware.
type Integrations interface {
	// Authenticate reads an integration's access token.
	Authenticate(ctx context.Context, token string) (integrations.Access, error)
	// CountCall counts a call against the integration's calls per minute.
	CountCall(ctx context.Context, a integrations.Access) (integrations.Rate, error)
	// RecordCall records a call in the integration's history and metrics.
	RecordCall(p integrations.CallParams)
}

// MFA tells what the instance requires of its admins' second factors.
type MFA interface {
	// RequiredForInstanceAdmins tells whether the instance admin routes
	// need a session that passed a second factor.
	RequiredForInstanceAdmins(ctx context.Context) (bool, error)
	// HasFactor tells whether a user has a second factor.
	HasFactor(ctx context.Context, user types.IDV7) (bool, error)
}

// Users is the subset of the users handler used by the auth middleware.
type Users interface {
	// Get retrieves a user by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}
