package saas

import (
	"context"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
)

// SaaS manages the plans, the workspaces and their integrations for a SaaS,
// and reads their usage.
type SaaS interface {
	CheckPlan(ctx context.Context, externalID, plan string) (saasPkg.PlanCheck, error)
	CheckSlug(ctx context.Context, slug string) (saasPkg.SlugStatus, error)
	DeletePlan(ctx context.Context, externalID string) error
	DeleteWorkspace(ctx context.Context, externalID string) error
	GetWorkspace(ctx context.Context, externalID string) (saasPkg.Managed, error)
	PutIntegration(ctx context.Context, externalID, manifestURL string) (integrations.Integration, bool, error)
	PutPlan(ctx context.Context, externalID string, spec saasPkg.PlanSpec) (*plans.Plan, bool, error)
	PutWorkspace(
		ctx context.Context,
		externalID string,
		spec saasPkg.WorkspaceSpec,
	) (saasPkg.Managed, bool, error)
	Usage(ctx context.Context) (saasPkg.Usage, error)
}
