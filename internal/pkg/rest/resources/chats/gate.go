package chats

import (
	"context"
	"fmt"

	"busypeople.tech/server/internal/pkg/rest/middlewares/workspace"
)

// gate wraps a handler of the resource: every chat route answers 403 when
// the request's workspace does not have chats (see
// [module.Instance.RequireEnabled]). Routes are registered with it.
func gate[In, Out any](r *Resources, h func(context.Context, In) (Out, error)) func(context.Context, In) (Out, error) {
	return func(ctx context.Context, in In) (Out, error) {
		if ws := workspace.GetWorkspace(ctx); ws != nil {
			if err := r.chats.RequireEnabled(ctx, ws.ID()); err != nil {
				var zero Out
				if restErr := chatError(ctx, err); restErr != nil {
					return zero, restErr
				}
				return zero, fmt.Errorf("failed to check chats are enabled: %w", err)
			}
		}
		return h(ctx, in)
	}
}
