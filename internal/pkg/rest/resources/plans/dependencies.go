package plans

import (
	"context"

	"github.com/jackc/pgx/v5"

	plansPkg "busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/pkg/types"
)

// Plans is the subset of the plans handler used by the plans resource.
type Plans interface {
	Create(ctx context.Context, params plansPkg.CreateParams, tx ...pgx.Tx) (*plansPkg.Plan, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plansPkg.Plan, error)
	List(ctx context.Context, params plansPkg.ListParams, tx ...pgx.Tx) ([]*plansPkg.Plan, int64, error)
	Update(ctx context.Context, id types.IDV7, params plansPkg.UpdateParams, tx ...pgx.Tx) (*plansPkg.Plan, error)
	WorkspacesCount(ctx context.Context, plan types.IDV7) (int64, error)
}

// Workspaces is the subset of the workspaces handler used by the plans
// resource.
type Workspaces interface {
	// DeletePlan deletes a plan, taking it off the workspaces that have it.
	DeletePlan(ctx context.Context, plan types.IDV7, admin *types.IDV7) error
}
