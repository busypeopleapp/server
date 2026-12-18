package users

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrEmailAlreadyExists is returned when attempting to create a user with an email that is already taken.
var ErrEmailAlreadyExists = errors.New("email already exists")

// CreateParams represents the parameters to create a user.
type CreateParams struct {
	Email         string            // Email address (must be unique).
	Password      string            // Optional hashed password.
	InstanceAdmin bool              // Whether the user is an instance administrator.
	Active        bool              // Whether the user account is active.
	Locale        repository.Locale // Optional locale.
	// Bot creates the bot of an integration instead of a person: it has
	// no password and is never an instance administrator.
	Bot bool
	// Admin is the acting admin recorded on the audit log entry.
	// nil records a system-initiated event. The REST layer typically sets this
	// from the authenticated context (`authctx.GetUserID(ctx)`).
	Admin *types.IDV7
}

// Create creates a new user, publishes a UserCreated broker message and
// records an admin log entry — all within a single transaction. If the
// caller passes an existing tx, it is reused (the caller owns commit).
func (i *Instance) Create(
	ctx context.Context,
	params CreateParams,
	withTX ...pgx.Tx,
) (User, error) {
	var tx pgx.Tx
	var err error
	shouldCommit := false
	if len(withTX) > 0 && withTX[0] != nil {
		tx = withTX[0]
	} else {
		tx, err = i.db.Write().GetConn().Begin(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to begin transaction: %w", err)
		}
		shouldCommit = true
		defer func(errp *error) {
			if *errp == nil {
				return
			}
			if errRollback := tx.Rollback(ctx); errRollback != nil {
				i.logger.Warn("failed to rollback transaction", zap.Error(errRollback))
			}
		}(&err)
	}

	usr, err := i.insertUser(ctx, tx, params)
	if err != nil {
		return nil, err
	}

	if err = i.publishUserCreated(ctx, tx, usr.ID()); err != nil {
		return nil, err
	}

	if err = i.logUserCreated(ctx, tx, usr.ID(), params.Admin); err != nil {
		return nil, err
	}

	if shouldCommit {
		if err = tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("failed to commit transaction: %w", err)
		}
	}
	AccountsCreatedTotal.Inc()
	return usr, nil
}

// insertUser inserts the user row in tx and returns the wrapped User.
func (i *Instance) insertUser(
	ctx context.Context,
	tx pgx.Tx,
	params CreateParams,
) (User, error) {
	dbParams := &repository.InsertUserParams{
		Email:         params.Email,
		InstanceAdmin: params.InstanceAdmin,
		Active:        params.Active,
	}
	if params.Password != "" {
		dbParams.Password = db.FromString(params.Password)
	}
	if params.Locale != "" {
		dbParams.Locale = repository.NullLocale{Valid: true, Locale: params.Locale}
	}
	if params.Bot {
		dbParams.Password = db.NullString("")
		dbParams.InstanceAdmin = false
		dbParams.Kind = repository.NullUserKind{Valid: true, UserKind: repository.UserKindBot}
	}

	row, err := i.db.Write().GetRepository().WithTx(tx).InsertUser(ctx, dbParams)
	if db.IsUniqueViolation(err) {
		return nil, ErrEmailAlreadyExists
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to create user")
		return nil, db.Error(err)
	}
	return i.newUser(row), nil
}

func (i *Instance) publishUserCreated(ctx context.Context, tx pgx.Tx, userID types.IDV7) error {
	if _, err := i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewUserCreated(userID),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish user created message: %w", err)
	}
	return nil
}

func (i *Instance) logUserCreated(
	ctx context.Context,
	tx pgx.Tx,
	userID types.IDV7,
	admin *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      repository.AdminLogActionCreate,
		SubjectType: repository.AdminLogSubjectTypeUser,
		SubjectID:   userID.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
