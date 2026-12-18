package plans

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
)

// ErrNameAlreadyExists is returned when attempting to create a plan with a name that is already taken.
var ErrNameAlreadyExists = errors.New("name already exists")

// CreateParams represents the parameters to create a plan.
type CreateParams struct {
	Name      string // Plan name (must be unique).
	Users     *int32 // Max users (nil = unlimited).
	Storage   *int64 // Max storage bytes (nil = unlimited).
	Messages  *int64 // Max messages (nil = unlimited).
	Projects  *int32 // Max projects (nil = unlimited).
	Documents *int32 // Max documents (nil = unlimited).
	// CallParticipants is the most people in a call (nil = unlimited).
	CallParticipants *int32
	// CallHours is the most hours of calls per calendar month (nil =
	// unlimited).
	CallHours *int32
	// Description describes the plan, for instance admins (nil or empty =
	// none).
	Description *string
	// Features are the features the plan includes (none when empty).
	Features []Feature
	// Limits are its limits on settings, by key (call_participants
	// aside).
	Limits map[LimitKey]int64
	// ExternalID is the identifier a SaaS manages the plan under (nil for
	// a local plan); taken by another, ErrUsedExternalID.
	ExternalID *string
}

// Create creates a new plan and returns it: [ErrUnknownFeature] or
// [ErrUnknownLimit] for features or limits no package registered.
func (i *Instance) Create(ctx context.Context, params CreateParams, tx ...pgx.Tx) (*Plan, error) {
	if err := checkContents(params.Features, params.Limits); err != nil {
		return nil, err
	}
	dbParams := &repository.InsertPlanParams{
		Name:       params.Name,
		ExternalID: db.FromStringPTR(params.ExternalID),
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
		dbParams.Description = db.NullString(*params.Description)
	}

	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	queries := i.db.Write().GetRepository().WithTx(txs[0])
	plan, err := queries.InsertPlan(ctx, dbParams)
	if db.IsUniqueViolationOn(err, externalIDIndex) {
		return nil, ErrUsedExternalID
	}
	if db.IsUniqueViolation(err) {
		return nil, ErrNameAlreadyExists
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to create plan")
		return nil, db.Error(err)
	}
	limits := make(map[LimitKey]*int64, len(params.Limits))
	for k, v := range params.Limits {
		limits[k] = &v
	}
	if err = i.writeContents(ctx, queries, plan.ID, &params.Features, limits); err != nil {
		return nil, err
	}
	created, err := i.withContents(ctx, queries, []*repository.Plan{plan})
	if err != nil {
		i.logger.Warn("failed to read the contents of a plan", zap.Error(err))
		return nil, db.Error(err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	return created[0], nil
}
