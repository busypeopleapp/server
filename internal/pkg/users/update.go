package users

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
)

// UpdateParams represents the parameters to update a user.
// Nil fields are not changed.
type UpdateParams struct {
	Password      *string            // Plaintext password (validated and hashed by Update).
	InstanceAdmin *bool              // Admin flag.
	Active        *bool              // Active flag.
	Locale        *repository.Locale // User locale.
	// TimeZone sets the user's IANA time zone, or clears it (the device's
	// is used); unset leaves it.
	TimeZone types.Patch[string]
	// Admin is the acting admin recorded on the audit log entry.
	// nil records a system-initiated event. The REST layer typically sets this
	// from the authenticated context (`authctx.GetUserID(ctx)`).
	Admin *types.IDV7
}

// Update partially updates the user, publishes a UserUpdated broker message
// and writes an admin log entry — all within a single transaction. If the
// caller passes an existing tx, it is reused (the caller owns commit, and
// calls ForgetCache once committed). On success, the user instance is
// updated in place and its cache entries are invalidated.
//
// When the receiver was constructed without a broker or adminlogs handler
// (e.g. via `UserFromDB(..., nil, nil)` in tests), the corresponding step
// is silently skipped.
func (u *UserInstance) Update(
	ctx context.Context,
	auth AuthHandler,
	params UpdateParams,
	withTX ...pgx.Tx,
) error {
	dbParams, err := u.buildUpdateUserParams(ctx, auth, params)
	if err != nil {
		return err
	}

	tx, shouldCommit, err := u.beginOrReuseTX(ctx, withTX)
	if err != nil {
		return err
	}
	if shouldCommit {
		defer func(errp *error) {
			if *errp == nil {
				return
			}
			_ = tx.Rollback(ctx)
		}(&err)
	}

	updated, err := u.db.Write().GetRepository().WithTx(tx).UpdateUser(ctx, dbParams)
	if err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}

	if u.broker != nil {
		if _, err = u.broker.Publish(
			ctx,
			broker.ChannelNormal,
			messages.NewUserUpdated(u.ID(), db.ToStringPTR(updated.TimeZone), localeOf(updated)),
			broker.WithTX(tx),
		); err != nil {
			return fmt.Errorf("failed to publish user updated message: %w", err)
		}
	}

	if u.adminLogs != nil {
		if _, err = u.adminLogs.Create(ctx, adminlogs.CreateParams{
			Admin:       params.Admin,
			Action:      repository.AdminLogActionUpdate,
			SubjectType: repository.AdminLogSubjectTypeUser,
			SubjectID:   u.ID().String(),
		}, tx); err != nil {
			return fmt.Errorf("failed to create admin log entry: %w", err)
		}
	}

	if err = u.publishInstanceAdminTransition(ctx, tx, params, updated); err != nil {
		return err
	}

	if shouldCommit {
		if err = tx.Commit(ctx); err != nil {
			return fmt.Errorf("failed to commit transaction: %w", err)
		}
	}

	// Once committed when the transaction is ours; with the caller's, it
	// calls ForgetCache again after committing.
	u.ForgetCache(ctx)
	u.data = updated
	return nil
}

// publishInstanceAdminTransition emits the side effects of an instance-admin
// flip: a `WorkspaceGrantAdmin` / `WorkspaceRevokeAdmin` broker event (with
// `WorkspaceID.Valid=false`) and a matching `workspace_admin` admin-log entry
// with empty SubjectID (the entity is the instance itself). Both are skipped
// when `params.InstanceAdmin == nil` or when the value didn't actually
// change, so subscribers and the audit log don't fire on no-op updates. The
// publish step is gated on the receiver having a broker, the log step on it
// having an adminlogs handler — matching how the surrounding `Update` flow
// guards its other side effects.
func (u *UserInstance) publishInstanceAdminTransition(
	ctx context.Context,
	tx pgx.Tx,
	params UpdateParams,
	updated *repository.User,
) error {
	if params.InstanceAdmin == nil {
		return nil
	}
	if u.data.InstanceAdmin == updated.InstanceAdmin {
		return nil
	}

	if u.broker != nil {
		var msg messages.Message
		if updated.InstanceAdmin {
			msg = messages.NewWorkspaceGrantAdmin(types.NullIDV7{}, u.ID())
		} else {
			msg = messages.NewWorkspaceRevokeAdmin(types.NullIDV7{}, u.ID())
		}
		if _, err := u.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
			return fmt.Errorf("failed to publish instance admin transition message: %w", err)
		}
	}

	if u.adminLogs != nil {
		action := repository.AdminLogActionCreate
		if !updated.InstanceAdmin {
			action = repository.AdminLogActionDelete
		}
		if _, err := u.adminLogs.Create(ctx, adminlogs.CreateParams{
			Admin:       params.Admin,
			Action:      action,
			SubjectType: repository.AdminLogSubjectTypeWorkspaceAdmin,
			SubjectID:   "",
			Metadata:    map[string]string{"user": u.ID().String()},
		}, tx); err != nil {
			return fmt.Errorf("failed to create instance admin log entry: %w", err)
		}
	}
	return nil
}

// buildUpdateUserParams validates the password (if any) and builds the
// UpdateUser SQL parameters.
func (u *UserInstance) buildUpdateUserParams(
	ctx context.Context,
	auth AuthHandler,
	params UpdateParams,
) (*repository.UpdateUserParams, error) {
	if u.Bot() && (params.Password != nil || params.InstanceAdmin != nil || params.Active != nil) {
		return nil, ErrBot
	}
	dbParams := &repository.UpdateUserParams{ID: u.ID()}

	if params.Password != nil {
		if err := auth.ValidatePassword(ctx, *params.Password); err != nil {
			return nil, err
		}
		hash, err := auth.CryptPassword(*params.Password)
		if err != nil {
			return nil, fmt.Errorf("failed to hash password: %w", err)
		}
		dbParams.Password = db.FromString(hash)
	}
	if params.InstanceAdmin != nil {
		dbParams.InstanceAdmin = db.FromBool(*params.InstanceAdmin)
	}
	if params.Active != nil {
		dbParams.Active = db.FromBool(*params.Active)
	}
	if params.Locale != nil {
		if _, err := i18n.Get(*params.Locale); err != nil {
			return nil, ErrInvalidLocale
		}
		dbParams.Locale = repository.NullLocale{Valid: true, Locale: *params.Locale}
	}
	switch {
	case params.TimeZone.Clear():
		dbParams.ClearTimeZone = true
	case params.TimeZone.Set:
		tz := *params.TimeZone.Value
		if !validTimeZone(tz) {
			return nil, ErrInvalidTimeZone
		}
		dbParams.TimeZone = db.FromString(tz)
	}
	return dbParams, nil
}

// validTimeZone tells whether the tz database knows a time zone.
func validTimeZone(tz string) bool {
	if tz == "" || tz == "Local" {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// localeOf is a user's locale code, empty when they have none.
func localeOf(u *repository.User) string {
	if !u.Locale.Valid {
		return ""
	}
	return string(u.Locale.Locale)
}

// beginOrReuseTX returns the caller-provided transaction, or begins a new
// one on the write connection. The bool indicates whether the caller owns
// commit (true means we begin/commit/rollback ourselves).
func (u *UserInstance) beginOrReuseTX(ctx context.Context, withTX []pgx.Tx) (pgx.Tx, bool, error) {
	if len(withTX) > 0 && withTX[0] != nil {
		return withTX[0], false, nil
	}
	tx, err := u.db.Write().GetConn().Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to begin transaction: %w", err)
	}
	return tx, true, nil
}

// Update updates a user by ID. Get and the underlying update share the same
// transaction so the read-modify-write pair is atomic. The publish + audit
// log work lives on `(*UserInstance).Update`. The user's cache entries are
// forgotten once committed; with the caller's transaction, the caller calls
// ForgetCache on the returned user after committing it.
func (i *Instance) Update(
	ctx context.Context,
	auth AuthHandler,
	userID types.IDV7,
	params UpdateParams,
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
			_ = tx.Rollback(ctx)
		}(&err)
	}

	usr, err := i.Get(ctx, userID, tx)
	if err != nil {
		return nil, err
	}
	if err = usr.Update(ctx, auth, params, tx); err != nil {
		return nil, err
	}

	if shouldCommit {
		if err = tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("failed to commit transaction: %w", err)
		}
		// usr.Update forgot the cache before the commit: a read meanwhile
		// may have put the old user back.
		usr.ForgetCache(ctx)
	}
	return usr, nil
}
