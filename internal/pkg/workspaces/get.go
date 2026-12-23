package workspaces

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchWorkspace is returned when a requested workspace does not exist.
	ErrNoSuchWorkspace = errors.New("no such workspace")
)

// Get retrieves a workspace by its identifier.
func (i *Instance) Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Workspace, error) {
	row := &repository.SelectWorkspaceByIDRow{}
	if err := i.cache.Once(
		ctx,
		getWorkspaceIDCacheKey(id),
		&row,
		workspaceCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
				SelectWorkspaceByID(ctx, id)
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchWorkspace
		}
		i.logger.Warn("failed to get workspace by id", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	}

	return i.workspaceFromRow(row), nil
}

// GetBySlug retrieves a workspace by its slug.
func (i *Instance) GetBySlug(ctx context.Context, slug string, tx ...pgx.Tx) (Workspace, error) {
	row := &repository.SelectWorkspaceBySlugRow{}
	if err := i.cache.Once(
		ctx,
		getWorkspaceSlugCacheKey(slug),
		&row,
		workspaceCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
				SelectWorkspaceBySlug(ctx, slug)
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchWorkspace
		}
		i.logger.Warn("failed to get workspace by slug", zap.String("slug", slug), zap.Error(err))
		return nil, db.Error(err)
	}

	return i.workspaceFromRow((*repository.SelectWorkspaceByIDRow)(row)), nil
}

// Count returns the number of workspaces.
func (i *Instance) Count(ctx context.Context, tx ...pgx.Tx) (int64, error) {
	count, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).CountWorkspaces(ctx)
	if err != nil {
		i.logger.Warn("failed to count workspaces", zap.Error(err))
		return 0, db.Error(err)
	}
	return count, nil
}

// workspaceFromRow builds a Workspace from a row with its plan, every
// column of the workspace kept. The queries joining workspaces_plans
// return rows of the same fields: convert them to this one.
func (i *Instance) workspaceFromRow(r *repository.SelectWorkspaceByIDRow) Workspace {
	return i.WorkspaceFromDB(repository.Workspace{
		ID:          r.ID,
		Name:        r.Name,
		Slug:        r.Slug,
		Description: r.Description,
		Storage:     r.Storage,
		DeletedAt:   r.DeletedAt,
		State:       r.State,
		ExternalID:  r.ExternalID,
		Owner:       r.Owner,
		NoStorage:   r.NoStorage,
	}, r.Plan)
}

func getWorkspaceIDCacheKey(id types.IDV7) string {
	return fmt.Sprintf("workspace:id:%s", id.String())
}

func getWorkspaceSlugCacheKey(slug string) string {
	return fmt.Sprintf("workspace:slug:%s", slug)
}
