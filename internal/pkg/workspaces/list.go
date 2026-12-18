package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
)

// ListParams represents the parameters to list workspaces.
type ListParams struct {
	Name *string // Optional name filter.
	Slug *string // Optional slug filter.
	// Deleted keeps the deleted workspaces only (true) or those in use
	// only (false); nil keeps both, those in use first.
	Deleted *bool

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// List returns a paginated list of workspaces matching the given parameters,
// deleted ones included unless [ListParams.Deleted] says otherwise (see
// [Workspace.DeletedAt]), after those in use: it is for instance admins.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]Workspace, int64, error) {
	dbParams := &repository.SelectWorkspacesParams{
		Limit:  params.Limit,
		Offset: params.Offset,
	}

	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.Slug != nil {
		dbParams.Slug = db.FromString(*params.Slug)
	}
	dbParams.Deleted = db.FromBoolPTR(params.Deleted)

	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	dbRes, err := queries.SelectWorkspaces(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list workspaces")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(dbRes) > 0 {
		total = dbRes[0].FullCount
	}

	return slicesteroid.Map(dbRes, func(w *repository.SelectWorkspacesRow) Workspace {
		return i.WorkspaceFromDB(w.Workspace, w.Plan)
	}), total, nil
}
