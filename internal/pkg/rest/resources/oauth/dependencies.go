package oauth

import (
	"context"

	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/pkg/types"
)

// OAuth is the subset of the authorization server used by the resource.
type OAuth interface {
	Request(ctx context.Context, id string) (module.Request, module.Client, error)
	Answer(ctx context.Context, params module.AnswerParams) (string, error)
	Availability(ctx context.Context, resource string, workspace types.IDV7) (module.Availability, error)
	Grants(ctx context.Context, workspace, user types.IDV7) ([]module.GrantInfo, error)
	RevokeGrant(ctx context.Context, workspace, user, id types.IDV7) error
	Calls(ctx context.Context, workspace, user, grant types.IDV7, limit, offset int32) ([]module.Call, int64, error)
	ClientLogo(ctx context.Context, id types.IDV7, size int) (module.Logo, error)
}
