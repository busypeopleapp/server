package identities

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/pkg/types"
)

// GetInput lists the caller's identities.
type GetInput struct {
	auth.AuthenticatedUser
}

// DeleteInput unlinks an identity of the caller.
type DeleteInput struct {
	auth.AuthenticatedUser

	ID types.IDV7 `path:"identity_id" description:"Identifier of the identity"`
}
