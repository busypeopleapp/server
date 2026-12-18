package users

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/pkg/types"
)

// User is a user instance.
type User interface {
	// Active returns whether the user account is active.
	Active() bool
	// Bot returns whether the user is the bot of an integration, which
	// never signs in.
	Bot() bool
	// CreatedAt returns when the user was created.
	CreatedAt() time.Time
	// Email returns the email address of the user.
	Email() string
	// ForgetCache drops the user's cache entries (by id and by email). Update
	// and SetPassword call it; a caller passing them a transaction calls it
	// again once that transaction is committed: a read between the write and
	// the commit would put the old user back in the cache.
	ForgetCache(ctx context.Context)
	// GetAllNames gets all names of user (instance and all workspaces).
	GetAllNames(ctx context.Context, tx ...pgx.Tx) (map[types.NullIDV7]Names, error)
	// GetNames gets names of user for workspace. When no row exists for the
	// requested workspace, falls back to the instance-level names
	// (workspace = NULL). Calling with a NULL workspace returns the
	// instance-level names directly without fallback.
	GetNames(ctx context.Context, workspace types.NullIDV7, tx ...pgx.Tx) (Names, error)
	// HasPassword returns whether the user has a password set.
	HasPassword() bool
	// ID returns the identifier of the user.
	ID() types.IDV7
	// InstanceAdmin returns whether the user is an instance administrator.
	InstanceAdmin() bool
	// Locale gets user's locale.
	Locale() i18n.Locale
	// Password returns the hashed password string.
	// Returns an empty string if no password is set.
	Password() string
	// SetNames sets names of user for workspace and return them updated.
	// An empty value ("") means REMOVE, nil means do not change.
	SetNames(ctx context.Context, workspace types.NullIDV7, names Names, tx ...pgx.Tx) (Names, error)
	// SetPassword validates, hashes and persists a new password for the user,
	// updates the instance and forgets the user's cache entries (see
	// ForgetCache for a caller's transaction).
	SetPassword(ctx context.Context, ph AuthHandler, password string, tx ...pgx.Tx) error
	// TimeZone returns the user's IANA time zone; nil means the device's.
	TimeZone() *string
	// Update partially updates the user. Nil fields in UpdateParams are not changed.
	// On success, the user instance is updated in place.
	Update(ctx context.Context, auth AuthHandler, params UpdateParams, tx ...pgx.Tx) error
	// UpdatedAt returns when the user was last updated.
	UpdatedAt() time.Time
}

// UserInstance is the concrete implementation of the User interface.
type UserInstance struct {
	adminLogs AdminLogs
	broker    Broker
	cache     cachestore.Storer
	data      *repository.User
	db        db.Handler
}

// UserFromDB creates a User instance from a *repository.User.
//
// `broker` and `adminLogs` are required for `Update` to publish a
// `UserUpdated` message and write an audit-log entry. They may be nil in
// tests that do not exercise `Update`; `Update` will skip the corresponding
// step when its dependency is nil.
func UserFromDB(
	data *repository.User,
	db db.Handler,
	cache cachestore.Storer,
	broker Broker,
	adminLogs AdminLogs,
) User {
	return &UserInstance{
		adminLogs: adminLogs,
		broker:    broker,
		cache:     cache,
		data:      data,
		db:        db,
	}
}

// Active returns whether the user account is active.
func (u *UserInstance) Active() bool {
	return u.data.Active
}

// Bot returns whether the user is the bot of an integration.
func (u *UserInstance) Bot() bool {
	return u.data.Kind == repository.UserKindBot
}

// CreatedAt returns when the user was created.
func (u *UserInstance) CreatedAt() time.Time {
	return u.data.CreatedAt
}

// Email returns the email address of the user.
func (u *UserInstance) Email() string {
	return u.data.Email
}

// HasPassword returns whether the user has a password set.
func (u *UserInstance) HasPassword() bool {
	return u.data.Password.Valid
}

// ID returns the identifier of the user.
func (u *UserInstance) ID() types.IDV7 {
	return u.data.ID
}

// InstanceAdmin returns whether the user is an instance administrator.
func (u *UserInstance) InstanceAdmin() bool {
	return u.data.InstanceAdmin
}

// Password returns the hashed password string.
func (u *UserInstance) Password() string {
	return u.data.Password.String
}

// UpdatedAt returns when the user was last updated.
func (u *UserInstance) UpdatedAt() time.Time {
	return u.data.UpdatedAt
}

// Locale gets user's locale.
func (u *UserInstance) Locale() i18n.Locale {
	l := i18n.DefaultLocale
	if u.data.Locale.Valid {
		ll, err := i18n.Get(u.data.Locale.Locale)
		if err == nil {
			l = ll
		}
	}
	return l
}

// TimeZone returns the user's IANA time zone; nil means the device's.
func (u *UserInstance) TimeZone() *string {
	return db.ToStringPTR(u.data.TimeZone)
}

// ForgetCache drops the user's cache entries, by id and by email.
func (u *UserInstance) ForgetCache(ctx context.Context) {
	if u.cache == nil {
		return
	}
	u.cache.Delete(ctx, getUserCacheKey(u.ID()))
	u.cache.Delete(ctx, getUserEmailCacheKey(u.data.Email))
}

// SetPassword validates, hashes and persists a new password for the user,
// updates the instance and forgets the user's cache entries: until then,
// a sign-in would check the old password against a cached user. With a
// caller's transaction, the caller calls ForgetCache again once committed.
func (u *UserInstance) SetPassword(ctx context.Context, ph AuthHandler, password string, tx ...pgx.Tx) error {
	if u.Bot() {
		return ErrBot
	}
	if err := ph.ValidatePassword(ctx, password); err != nil {
		return err
	}

	hash, err := ph.CryptPassword(password)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	updated, err := repository.QWithOptionalTX(u.db.Write().GetRepository(), tx...).
		UpdateUser(ctx, &repository.UpdateUserParams{
			ID:       u.ID(),
			Password: db.FromString(hash),
		})
	if err != nil {
		return fmt.Errorf("failed to update user password: %w", err)
	}

	u.ForgetCache(ctx)
	u.data = updated
	return nil
}
