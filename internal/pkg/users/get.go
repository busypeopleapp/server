package users

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchUser is returned when a requested user does not exist.
	ErrNoSuchUser = errors.New("no such user")
	// ErrBot is returned when changing what only a person has (a
	// password, an account, instance admin rights) on an integration's
	// bot.
	ErrBot = errors.New("the user is an integration's bot")
	// ErrInvalidTimeZone is returned for a time zone the tz database does
	// not know.
	ErrInvalidTimeZone = errors.New("invalid time zone")
	// ErrInvalidLocale is returned for a locale the server does not
	// support.
	ErrInvalidLocale = errors.New("invalid locale")
)

const userCacheTTL = 10 * time.Minute

// Get retrieves a user by its identifier.
func (i *Instance) Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (User, error) {
	row := &repository.User{}
	if err := i.cache.Once(
		ctx,
		getUserCacheKey(id),
		&row,
		userCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
				SelectUserByID(ctx, id)
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchUser
		}
		log.Failure(i.logger, "failed to get user by id", err, zap.String("id", id.String()))
		return nil, db.Error(err)
	}
	return i.newUser(row), nil
}

// GetByEmail retrieves a user by its email address.
func (i *Instance) GetByEmail(ctx context.Context, email string, tx ...pgx.Tx) (User, error) {
	row := &repository.User{}
	if err := i.cache.Once(
		ctx,
		getUserEmailCacheKey(email),
		&row,
		userCacheTTL,
		func(ctx context.Context) (any, error) {
			return repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
				SelectUserByEmail(ctx, email)
		},
	); err != nil {
		if db.IsErrNotFound(err) {
			return nil, ErrNoSuchUser
		}
		log.Failure(i.logger, "failed to get user by email", err)
		return nil, db.Error(err)
	}
	return i.newUser(row), nil
}

func (i *Instance) newUser(data *repository.User) User {
	return UserFromDB(data, i.db, i.cache, i.broker, i.adminLogs)
}

func getUserCacheKey(id types.IDV7) string {
	return fmt.Sprintf("user:%s", id.String())
}

func getUserEmailCacheKey(email string) string {
	h := sha256.New()
	h.Write([]byte(email))
	return fmt.Sprintf("user-email:%x", h.Sum(nil))
}
