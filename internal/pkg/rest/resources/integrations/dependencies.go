package integrations

import (
	"context"

	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/pkg/types"
)

// Integrations is the subset of the integrations handler used by the
// resource.
type Integrations interface {
	Availability(ctx context.Context, workspace types.IDV7) error
	Max(ctx context.Context, workspace types.IDV7) (int64, error)
	List(ctx context.Context, workspace types.IDV7) ([]module.Integration, error)
	Get(ctx context.Context, workspace, id types.IDV7) (module.Integration, error)
	Preview(ctx context.Context, workspace types.IDV7, manifestURL string) (module.Preview, error)
	Add(ctx context.Context, p module.AddParams) (module.Integration, error)
	SetupRedirect(ctx context.Context, workspace, id types.IDV7) (string, error)
	Approve(ctx context.Context, workspace, id types.IDV7, digest string, admin types.IDV7) (module.Integration, error)
	RotateSecret(ctx context.Context, workspace, id, admin types.IDV7) (string, error)
	Remove(ctx context.Context, workspace, id, admin types.IDV7) error
	Exchange(ctx context.Context, code string) (module.Credentials, error)
	SettingsRedirect(ctx context.Context, workspace, id, admin types.IDV7) (string, error)
	ExchangeSettings(ctx context.Context, access module.Access, code string) (module.SettingsAdmin, error)
	Logo(ctx context.Context, id types.IDV7, size int) ([]byte, string, error)
	Calls(ctx context.Context, workspace, id types.IDV7, limit, offset int32) ([]module.Call, int64, error)
	Webhooks(ctx context.Context, ids []types.IDV7) (map[types.IDV7]module.WebhookHealth, error)
	Deliveries(ctx context.Context, workspace, id types.IDV7, limit, offset int32) ([]module.Delivery, int64, error)
	ResumeWebhooks(ctx context.Context, workspace, id, admin types.IDV7) (module.Integration, error)
}
