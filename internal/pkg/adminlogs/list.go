package adminlogs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ListParams represents the filters and pagination for listing admin log entries.
// All filter fields are optional; nil means "no filter on this field".
type ListParams struct {
	Admin       *types.IDV7                     // filter by acting admin user
	Action      *repository.AdminLogAction      // filter by action type
	SubjectType *repository.AdminLogSubjectType // filter by subject type
	SubjectID   *string                         // exact match on subject ID
	From        *time.Time                      // entries created on or after this time
	To          *time.Time                      // entries created strictly before this time

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// List returns a paginated slice of admin log entries matching the given filters,
// ordered by creation time descending. The second return value is the total
// number of entries matching the filters before pagination.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]*AdminLog, int64, error) {
	dbParams := &repository.SelectAdminLogsParams{
		Limit:  params.Limit,
		Offset: params.Offset,
	}
	if params.Admin != nil {
		dbParams.Admin = types.NullIDV7{IDV7: *params.Admin, Valid: true}
	}
	if params.Action != nil {
		dbParams.Action = repository.NullAdminLogAction{AdminLogAction: *params.Action, Valid: true}
	}
	if params.SubjectType != nil {
		dbParams.SubjectType = repository.NullAdminLogSubjectType{
			AdminLogSubjectType: *params.SubjectType,
			Valid:               true,
		}
	}
	if params.SubjectID != nil {
		dbParams.SubjectID = db.FromString(*params.SubjectID)
	}
	if params.From != nil {
		dbParams.From = db.FromTime(*params.From)
	}
	if params.To != nil {
		dbParams.To = db.FromTime(*params.To)
	}

	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := queries.SelectAdminLogs(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list admin logs")
		return nil, 0, db.Error(err)
	}

	total := int64(0)
	res := make([]*AdminLog, len(rows))
	for j, row := range rows {
		res[j] = AdminLogFromDB(&repository.AdminLog{
			ID:          row.ID,
			Admin:       row.Admin,
			CreatedAt:   row.CreatedAt,
			Action:      row.Action,
			SubjectType: row.SubjectType,
			SubjectID:   row.SubjectID,
			Metadata:    row.Metadata,
			RequestID:   row.RequestID,
			IpAddress:   row.IpAddress,
		})
		total = row.FullCount
	}
	return res, total, nil
}
