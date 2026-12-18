package guests

import (
	"context"

	module "busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/pkg/types"
)

// Guests lists and revokes the invitations of a workspace.
type Guests interface {
	Invitations(ctx context.Context, params module.InvitationsParams) ([]module.Invitation, int64, error)
	RevokeInvitation(ctx context.Context, workspace, id types.IDV7) error
}
