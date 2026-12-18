package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/users"
)

// Classic is a classic authentication method (email/password).
// If user is not found or if password is invalid, it returns nil for both user and error.
func (i *I) Classic(ctx context.Context, email, password string, tx ...pgx.Tx) (users.User, error) {
	usr, err := i.users.GetByEmail(ctx, email, tx...)
	if err != nil {
		if errors.Is(err, users.ErrNoSuchUser) {
			LoginsTotal.Inc("bad_credentials")
			return nil, nil
		}
		LoginsTotal.Inc("error")
		return nil, err
	}
	if !usr.HasPassword() || !usr.Active() {
		LoginsTotal.Inc("inactive")
		return nil, ErrNotValidatedYet
	}

	ok, err := argon2id.ComparePasswordAndHash(password, usr.Password())
	if err != nil {
		LoginsTotal.Inc("error")
		return nil, err
	}
	if !ok {
		LoginsTotal.Inc("bad_credentials")
		return nil, nil
	}
	LoginsTotal.Inc("success")
	return usr, nil
}

// CheckPassword tells whether a password is the user's. A user without a
// password (identity provider only) never matches.
func (i *I) CheckPassword(usr users.User, password string) (bool, error) {
	if !usr.HasPassword() || password == "" {
		return false, nil
	}
	ok, err := argon2id.ComparePasswordAndHash(password, usr.Password())
	if err != nil {
		return false, fmt.Errorf("failed to compare the password: %w", err)
	}
	return ok, nil
}
