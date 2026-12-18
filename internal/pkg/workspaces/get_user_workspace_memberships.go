package workspaces

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// WorkspaceMembership represents a user's membership in a workspace.
type WorkspaceMembership struct {
	ID      types.IDV7
	Slug    string
	IsAdmin bool
	Since   time.Time
}

// GetUserWorkspaceMemberships returns the workspace memberships for a user.
func (i *Instance) GetUserWorkspaceMemberships(
	ctx context.Context,
	userID types.IDV7,
	tx ...pgx.Tx,
) ([]WorkspaceMembership, error) {
	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := queries.SelectUserWorkspaceMemberships(ctx, userID)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get user workspace memberships")
		return nil, db.Error(err)
	}

	return slicesteroid.Map(rows, func(r *repository.SelectUserWorkspaceMembershipsRow) WorkspaceMembership {
		return WorkspaceMembership{
			ID:      r.ID,
			Slug:    r.Slug,
			IsAdmin: r.IsAdmin,
			Since:   r.AddedOn,
		}
	}), nil
}
