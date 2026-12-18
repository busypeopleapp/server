package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ActiveMembersByEmail returns which of `emails` (lowercase) are addresses
// of active members of a workspace, with the member of each. An address of
// someone with an account elsewhere on the instance is left out, like an
// unknown one.
func (i *Instance) ActiveMembersByEmail(
	ctx context.Context,
	workspace types.IDV7,
	emails []string,
	tx ...pgx.Tx,
) (map[string]types.IDV7, error) {
	if len(emails) == 0 {
		return map[string]types.IDV7{}, nil
	}
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectActiveWorkspaceMembersByEmail(ctx, &repository.SelectActiveWorkspaceMembersByEmailParams{
			Workspace: workspace, Emails: emails,
		})
	if err != nil {
		i.logger.Warn("failed to list active workspace members by email",
			zap.String("workspace_id", workspace.String()), zap.Error(err))
		return nil, db.Error(err)
	}
	out := make(map[string]types.IDV7, len(rows))
	for _, r := range rows {
		out[r.Email] = r.ID
	}
	return out, nil
}
