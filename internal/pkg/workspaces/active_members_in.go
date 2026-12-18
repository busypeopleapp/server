package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ActiveMembersIn returns the subset of `users` that are active members
// of the given workspace. Cheap bulk membership validation in a single
// round-trip — useful for routes that need to check several user IDs
// at once (e.g. project creation with initial members). The result is
// not cached; callers that need to repeatedly check a single membership
// should use [Workspace.IsMember] / [Workspace.GetMemberInfos] instead.
func (i *Instance) ActiveMembersIn(
	ctx context.Context,
	workspace types.IDV7,
	users []types.IDV7,
	tx ...pgx.Tx,
) ([]types.IDV7, error) {
	if len(users) == 0 {
		return nil, nil
	}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := q.SelectActiveWorkspaceMembersIn(ctx, &repository.SelectActiveWorkspaceMembersInParams{
		Workspace: workspace,
		Users:     users,
	})
	if err != nil {
		i.logger.Warn(
			"failed to list active workspace members in set",
			zap.String("workspace_id", workspace.String()),
			zap.Error(err),
		)
		return nil, db.Error(err)
	}
	return rows, nil
}
