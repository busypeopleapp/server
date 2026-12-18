package plans

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

var (
	// ErrUsedExternalID is returned when another plan is already managed
	// under an external identifier.
	ErrUsedExternalID = errors.New("external id already used")
)

// externalIDIndex is the unique index of the plans' external ids.
const externalIDIndex = "plans_external_id_index"

// GetByExternalID retrieves the plan a SaaS manages under an external
// identifier, with its features and limits; not cached. [ErrNoSuchPlan]
// when there is none.
func (i *Instance) GetByExternalID(ctx context.Context, externalID string, tx ...pgx.Tx) (*Plan, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectPlanByExternalID(ctx, externalID)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchPlan
	}
	if err != nil {
		i.logger.Warn("failed to get plan by external id", zap.Error(err))
		return nil, db.Error(err)
	}
	found, err := i.withContents(ctx, q, []*repository.Plan{row})
	if err != nil {
		i.logger.Warn("failed to read the contents of a plan", zap.Error(err))
		return nil, db.Error(err)
	}
	return found[0], nil
}
