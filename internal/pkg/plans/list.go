package plans

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ListParamsOrder defines the ordering options for listing plans.
type ListParamsOrder string

// Ordering options for listing plans.
const (
	OrderUpdated ListParamsOrder = "updated" // Order by last update date (default)
	OrderName    ListParamsOrder = "name"    // Order by name
)

// ListParams represents the parameters to list plans.
type ListParams struct {
	Name      *string // Partial match on plan name.
	Order     ListParamsOrder
	OrderDesc bool

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// List returns a paginated list of plans matching the given parameters.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]*Plan, int64, error) {
	dbParams := &repository.SelectPlansParams{
		Limit:  params.Limit,
		Offset: params.Offset,
	}

	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.Order != "" && params.Order != OrderUpdated {
		dbParams.Order = db.FromString(string(params.Order))
	}
	if params.OrderDesc {
		dbParams.Desc = db.FromBool(true)
	}

	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	dbRes, err := queries.SelectPlans(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list plans")
		return nil, 0, db.Error(err)
	}

	total := int64(0)
	rows := make([]*repository.Plan, len(dbRes))
	counts := make(map[types.IDV7]int64, len(dbRes))
	for j, row := range dbRes {
		rows[j] = &repository.Plan{
			ID:               row.ID,
			Name:             row.Name,
			Users:            row.Users,
			Storage:          row.Storage,
			Messages:         row.Messages,
			Projects:         row.Projects,
			Documents:        row.Documents,
			CallParticipants: row.CallParticipants,
			CallHours:        row.CallHours,
			Description:      row.Description,
			ExternalID:       row.ExternalID,
			CreatedAt:        row.CreatedAt,
			UpdatedAt:        row.UpdatedAt,
		}
		counts[row.ID] = row.WorkspacesCount
		total = row.FullCount
	}
	res, err := i.withContents(ctx, queries, rows)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list the contents of plans")
		return nil, 0, db.Error(err)
	}

	for _, p := range res {
		p.workspaces = new(counts[p.ID()])
	}
	return res, total, nil
}

// WorkspacesCount tells how many workspaces a plan is assigned to, read
// live (List gives it with each plan).
func (i *Instance) WorkspacesCount(ctx context.Context, plan types.IDV7) (int64, error) {
	n, err := i.db.Read().GetRepository().CountPlanWorkspaces(ctx, plan)
	if err != nil {
		i.logger.Warn("failed to count the workspaces of a plan", zap.Error(err))
		return 0, db.Error(err)
	}
	return n, nil
}
