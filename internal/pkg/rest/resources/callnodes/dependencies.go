package callnodes

import (
	"context"
	"net/http"

	module "busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// CallNodes manages the nodes and the keys of the calls.
type CallNodes interface {
	Create(ctx context.Context, params module.CreateParams) (*module.Node, string, error)
	Delete(ctx context.Context, id types.IDV7, force bool, actor *types.IDV7) error
	Get(ctx context.Context, id types.IDV7) (*module.Node, error)
	KeyStates(ctx context.Context) ([]module.KeyState, error)
	List(ctx context.Context, params module.ListParams) ([]*module.Node, int64, error)
	ReplaceKey(ctx context.Context, id types.IDV7, dropOld bool, actor *types.IDV7) (*module.Node, string, error)
	RotateKey(
		ctx context.Context,
		kind repository.CallKeyKind,
		dropOld bool,
		actor *types.IDV7,
	) (module.KeyState, error)
	Update(ctx context.Context, id types.IDV7, params module.UpdateParams) (*module.Node, error)
}

// Control carries the connections of the nodes.
type Control interface {
	http.Handler
}
