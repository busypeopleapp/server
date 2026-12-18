package plans

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// UpdateParams represents the parameters to update a plan.
// Nil fields are not changed. Setting an integer field to a negative value removes the limit (sets NULL in DB).
type UpdateParams struct {
	Name      *string // Plan name.
	Users     *int32  // Max users (nil = no change, negative = remove limit).
	Storage   *int64  // Max storage bytes (nil = no change, negative = remove limit).
	Messages  *int64  // Max messages (nil = no change, negative = remove limit).
	Projects  *int32  // Max projects (nil = no change, negative = remove limit).
	Documents *int32  // Max documents (nil = no change, negative = remove limit).
	// CallParticipants is the most people in a call (nil = no change,
	// negative = remove limit).
	CallParticipants *int32
	// CallHours is the most hours of calls per calendar month (nil = no
	// change, negative = remove limit).
	CallHours *int32
	// Description describes the plan (nil = no change, empty = remove it).
	Description *string
	// Features replaces the features the plan includes (nil = no change).
	Features *[]Feature
	// Limits changes its limits on settings, by key: a value sets it, nil
	// or a negative one removes it; keys left out are kept.
	Limits map[LimitKey]*int64
}

// Update partially updates a plan. On success, the updated plan is returned.
func (i *Instance) Update(ctx context.Context, id types.IDV7, params UpdateParams, tx ...pgx.Tx) (*Plan, error) {
	check := make(map[LimitKey]int64, len(params.Limits))
	for k := range params.Limits {
		check[k] = 0
	}
	var features []Feature
	if params.Features != nil {
		features = *params.Features
	}
	if err := checkContents(features, check); err != nil {
		return nil, err
	}
	dbParams := updateParams(id, params)

	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	queries := i.db.Write().GetRepository().WithTx(txs[0])
	entitled := params.Features != nil || params.Limits != nil || params.CallParticipants != nil
	var before Entitlements
	if entitled {
		if before, err = i.entitlementsOf(ctx, queries, id); err != nil {
			return nil, err
		}
	}
	updated, err := queries.UpdatePlan(ctx, dbParams)
	if err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchPlan
		}
		if db.IsUniqueViolation(err) {
			return nil, ErrNameAlreadyExists
		}
		i.logger.With(zap.Error(err)).Warn("failed to update plan")
		return nil, db.Error(err)
	}

	if err = i.writeContents(ctx, queries, updated.ID, params.Features, params.Limits); err != nil {
		return nil, err
	}
	plans, err := i.withContents(ctx, queries, []*repository.Plan{updated})
	if err != nil {
		i.logger.Warn("failed to read the contents of a plan", zap.Error(err))
		return nil, db.Error(err)
	}
	if entitled {
		if _, err = i.broker.Publish(ctx, broker.ChannelNormal, messages.NewPlanUpdated(
			id, before.Snapshot(), NewEntitlements(plans[0]).Snapshot(),
		), broker.WithTX(txs[0])); err != nil {
			return nil, fmt.Errorf("failed to publish the plan change: %w", err)
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	i.cache.Delete(ctx, planCacheKey(id))
	return plans[0], nil
}

// writeContents writes the features (when given) and the limits on
// settings of a plan: a nil or negative limit removes it.
func (i *Instance) writeContents(
	ctx context.Context,
	q repository.TXQuerier,
	plan types.IDV7,
	features *[]Feature,
	limits map[LimitKey]*int64,
) error {
	if features != nil {
		keys := make([]string, 0, len(*features))
		for _, f := range *features {
			keys = append(keys, string(f))
		}
		if err := q.ReplacePlanFeatures(ctx, &repository.ReplacePlanFeaturesParams{
			Plan: plan, Features: keys,
		}); err != nil {
			i.logger.Warn("failed to write the features of a plan", zap.Error(err))
			return db.Error(err)
		}
	}
	for k, v := range limits {
		var err error
		if v == nil || *v < 0 {
			err = q.DeletePlanLimit(ctx, &repository.DeletePlanLimitParams{Plan: plan, Key: string(k)})
		} else {
			err = q.UpsertPlanLimit(ctx, &repository.UpsertPlanLimitParams{Plan: plan, Key: string(k), Value: *v})
		}
		if err != nil {
			i.logger.Warn("failed to write a limit of a plan", zap.Error(err))
			return db.Error(err)
		}
	}
	return nil
}

// entitlementsOf reads what a plan allows now, in a transaction. A plan
// that does not exist is left to the update to report.
func (i *Instance) entitlementsOf(ctx context.Context, q repository.TXQuerier, id types.IDV7) (Entitlements, error) {
	row, err := q.SelectPlanByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Entitlements{}, nil
	}
	if err != nil {
		i.logger.Warn("failed to read a plan", zap.Error(err))
		return Entitlements{}, db.Error(err)
	}
	plans, err := i.withContents(ctx, q, []*repository.Plan{row})
	if err != nil {
		i.logger.Warn("failed to read the contents of a plan", zap.Error(err))
		return Entitlements{}, db.Error(err)
	}
	return NewEntitlements(plans[0]), nil
}

// updateParams builds the row changes of an update.
func updateParams(id types.IDV7, params UpdateParams) *repository.UpdatePlanParams {
	dbParams := &repository.UpdatePlanParams{
		ID: id,
	}

	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.Users != nil {
		dbParams.Users = db.FromInt4(*params.Users)
	}
	if params.Storage != nil {
		dbParams.Storage = db.FromInt8(*params.Storage)
	}
	if params.Messages != nil {
		dbParams.Messages = db.FromInt8(*params.Messages)
	}
	if params.Projects != nil {
		dbParams.Projects = db.FromInt4(*params.Projects)
	}
	if params.Documents != nil {
		dbParams.Documents = db.FromInt4(*params.Documents)
	}
	if params.CallParticipants != nil {
		dbParams.CallParticipants = db.FromInt4(*params.CallParticipants)
	}
	if params.CallHours != nil {
		dbParams.CallHours = db.FromInt4(*params.CallHours)
	}
	if params.Description != nil {
		dbParams.Description = db.FromString(*params.Description)
	}
	return dbParams
}
