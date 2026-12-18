package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// GetUserWorkspaces returns the workspaces a user is an active member of.
func (i *Instance) GetUserWorkspaces(ctx context.Context, userID types.IDV7, tx ...pgx.Tx) ([]Workspace, error) {
	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	dbRes, err := queries.SelectUserWorkspaces(ctx, userID)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get user workspaces")
		return nil, db.Error(err)
	}

	return slicesteroid.Map(dbRes, func(w *repository.SelectUserWorkspacesRow) Workspace {
		return i.workspaceFromRow((*repository.SelectWorkspaceByIDRow)(w))
	}), nil
}
