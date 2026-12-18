package identities

import (
	"context"

	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// SignIn keeps the identities linked to the accounts.
type SignIn interface {
	Identities(ctx context.Context, user users.User) ([]signin.LinkedIdentity, error)
	Unlink(ctx context.Context, user users.User, id types.IDV7) error
}
