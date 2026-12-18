package users

import (
	"context"
)

// AuthHandler validates and hashes passwords.
// This interface avoids a circular import with the auth package.
type AuthHandler interface {
	CryptPassword(password string) (string, error)
	ValidatePassword(ctx context.Context, password string) error
}
