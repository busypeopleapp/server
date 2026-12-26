package licences

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
)

// GetInput is the input for listing the licences.
type GetInput struct {
	auth.MaybeAuthenticatedUser

	IfNoneMatch string `header:"If-None-Match" description:"ETag of the list the client has: 304 while it is still the same"`
}
