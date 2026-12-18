package workspaces

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrUsedExternalID is returned when another workspace is already
	// managed under an external identifier.
	ErrUsedExternalID = errors.New("external id already used")
)

// externalIDIndex is the unique index of the workspaces' external ids.
const externalIDIndex = "workspaces_external_id_index"

// GetByExternalID retrieves the workspace a SaaS manages under an
// external identifier, deleted or not (see [Workspace.DeletedAt]); not
// cached. [ErrNoSuchWorkspace] when there is none.
func (i *Instance) GetByExternalID(ctx context.Context, externalID string, tx ...pgx.Tx) (Workspace, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectWorkspaceByExternalID(ctx, externalID)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchWorkspace
	}
	if err != nil {
		i.logger.Warn("failed to get workspace by external id", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.workspaceFromRow((*repository.SelectWorkspaceByIDRow)(row)), nil
}

// IsManaged tells whether a SaaS manages a workspace, deleted or not:
// instance admins do not change those. [ErrNoSuchWorkspace] when there is
// none, or it was purged.
func (i *Instance) IsManaged(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (bool, error) {
	externalID, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectWorkspaceExternalID(ctx, id)
	if db.IsErrNotFound(err) {
		return false, ErrNoSuchWorkspace
	}
	if err != nil {
		i.logger.Warn("failed to read the external id of a workspace", zap.Error(err))
		return false, db.Error(err)
	}
	return externalID.Valid, nil
}

// SetOwner names the owner a SaaS invited for a workspace (an invalid id:
// none), and drops the workspace's caches.
func (i *Instance) SetOwner(ctx context.Context, workspace Workspace, owner types.NullIDV7, tx ...pgx.Tx) error {
	err := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...).
		SetWorkspaceOwner(ctx, &repository.SetWorkspaceOwnerParams{ID: workspace.ID(), Owner: owner})
	if err != nil {
		i.logger.Warn("failed to set the workspace owner", zap.Error(err))
		return db.Error(err)
	}
	i.cache.Delete(ctx, getWorkspaceIDCacheKey(workspace.ID()))
	i.cache.Delete(ctx, getWorkspaceSlugCacheKey(workspace.Slug()))
	return nil
}
