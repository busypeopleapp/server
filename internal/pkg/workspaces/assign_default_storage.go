package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// AssignDefaultStorage gives the instance's default storage to the
// workspaces waiting for one: those created while there was none, not those
// created with [CreateParams].NoStorage. It publishes WorkspaceUpdated and
// records an admin log entry for each, in the caller's transaction. The
// caller calls the function returned once committed, to drop the caches of
// these workspaces.
func (i *Instance) AssignDefaultStorage(ctx context.Context, tx pgx.Tx) (func(context.Context), error) {
	assigned, err := i.db.Write().GetRepository().WithTx(tx).AssignDefaultStorage(ctx)
	if err != nil {
		i.logger.Warn("failed to assign the default storage to workspaces", zap.Error(err))
		return nil, db.Error(err)
	}
	for _, w := range assigned {
		if err = i.publishWorkspaceUpdated(ctx, tx, w.ID); err != nil {
			return nil, err
		}
		if err = i.logWorkspaceAction(ctx, tx, w.ID, repository.AdminLogActionUpdate, nil); err != nil {
			return nil, err
		}
	}
	return func(ctx context.Context) {
		for _, w := range assigned {
			i.cache.Delete(ctx, getWorkspaceIDCacheKey(w.ID))
			i.cache.Delete(ctx, getWorkspaceSlugCacheKey(w.Slug))
		}
	}, nil
}
