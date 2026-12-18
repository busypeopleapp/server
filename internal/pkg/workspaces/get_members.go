package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// GetMembers returns the workspace-membership read-model for every
// user id in `users` that is or was a member of the workspace (Removed
// is true for a removed one). Unknown / never-member ids are silently
// skipped — callers diff the
// returned slice against their input list if they care.
//
// Empty `users` short-circuits to an empty slice without hitting the
// DB. Result is ordered by user id ASC (deterministic for caller
// reduction); callers that need pagination should chunk at the call
// site. The row → [WorkspaceMember] mapping lives in `memberFromRow`
// (see get_member.go) so this batch path mirrors the single-row one
// exactly.
func (i *Instance) GetMembers(
	ctx context.Context,
	workspace types.IDV7,
	users []types.IDV7,
	tx ...pgx.Tx,
) ([]WorkspaceMember, error) {
	if len(users) == 0 {
		return []WorkspaceMember{}, nil
	}

	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectWorkspaceMembersByIDs(ctx, &repository.SelectWorkspaceMembersByIDsParams{
			Workspace: workspace,
			Users:     users,
		})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get workspace members batch")
		return nil, db.Error(err)
	}

	out := make([]WorkspaceMember, len(rows))
	for j, row := range rows {
		out[j] = memberFromRow(row.User, row.IsAdmin, row.AddedOn, row.MemberActive,
			row.Title, row.FirstName, row.MiddleName, row.LastName, row.Nickname, row.Position,
			row.Picture, row.PictureColor)
	}
	if err = i.hidePictures(ctx, workspace, out); err != nil {
		return nil, err
	}
	return out, nil
}
