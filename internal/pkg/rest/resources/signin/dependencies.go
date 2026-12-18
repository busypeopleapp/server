package signin

import (
	"context"

	signinPkg "busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/pkg/types"
)

// SignIn runs the sign-ins at the providers and the workspaces' identity
// providers.
type SignIn interface {
	Start(ctx context.Context, p signinPkg.StartParams) (signinPkg.Started, error)
	Callback(ctx context.Context, provider string, p signinPkg.CallbackParams) (string, error)
	Ticket(ctx context.Context, user, workspace types.IDV7, provider, intent, ret string) (string, error)
	Statuses(ctx context.Context) ([]signinPkg.ProviderStatus, error)
	ConnectionMethodOf(ctx context.Context, id types.IDV7) (string, error)
	SAMLMetadata(ctx context.Context, id types.IDV7) ([]byte, error)
}
