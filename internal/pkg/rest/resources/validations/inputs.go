package validations

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
)

// PasswordPostInput is the input for the password validation HEAD request.
type PasswordPostInput struct {
	auth.MaybeAuthenticatedUser

	Password string `json:"password" validate:"required"`
}
