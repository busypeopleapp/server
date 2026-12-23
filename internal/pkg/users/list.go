package users

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ListParamsOrder defines the ordering options for listing users.
type ListParamsOrder string

// Ordering options for listing users.
const (
	OrderCreation ListParamsOrder = "creation" // Order by creation date
	OrderEmail    ListParamsOrder = "email"    // Order by email address
	OrderRole     ListParamsOrder = "role"     // Order by role admin / user
	OrderActive   ListParamsOrder = "active"   // Order by active / inactive
)

// ListParams represents the parameters to list users.
type ListParams struct {
	Email     *string        // Partial match on user email.
	Workspace types.NullIDV7 // Restrict to the current members of this workspace.
	// Bots lists the bots of integrations instead of people.
	Bots      bool
	Order     ListParamsOrder
	OrderDesc bool

	Limit  int32 // Number of items to return.
	Offset int32 // Number of items to skip.
}

// List returns a paginated list of users matching the given parameters.
func (i *Instance) List(ctx context.Context, params ListParams, tx ...pgx.Tx) ([]User, int64, error) {
	dbParams := &repository.SelectUsersParams{
		Limit:     params.Limit,
		Offset:    params.Offset,
		Workspace: params.Workspace,
		Kind:      repository.NullUserKind{Valid: true, UserKind: repository.UserKindPerson},
	}
	if params.Bots {
		dbParams.Kind.UserKind = repository.UserKindBot
	}

	if params.Email != nil {
		dbParams.Email = db.FromString(*params.Email)
	}
	if params.Order != "" && params.Order != OrderCreation {
		dbParams.Order = db.FromString(string(params.Order))
	}
	if params.OrderDesc {
		dbParams.Desc = db.FromBool(true)
	}

	queries := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	dbRes, err := queries.SelectUsers(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list users")
		return nil, 0, db.Error(err)
	}

	total := int64(0)
	res := make([]User, len(dbRes))
	for j, w := range dbRes {
		res[j] = i.newUser(&w.User)
		total = w.FullCount
	}

	return res, total, nil
}
