package exports

import (
	"context"
	"io"

	module "busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/pkg/types"
)

// Exports starts, lists and opens the exports of members' data.
type Exports interface {
	Request(ctx context.Context, params module.RequestParams) (module.Export, bool, error)
	List(ctx context.Context, requester types.IDV7) ([]module.Export, error)
	Open(ctx context.Context, id, requester types.IDV7) (module.Export, io.ReadCloser, error)
}
