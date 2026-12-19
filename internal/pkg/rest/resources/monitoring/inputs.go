package monitoring

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
)

// ReadinessGetInput is the input for the readiness GET route.
type ReadinessGetInput struct {
	auth.MaybeAuthenticatedUser
}

// LivenessGetInput is the input for the liveness GET route.
type LivenessGetInput struct {
	auth.MaybeAuthenticatedUser
}

// VersionGetInput is the input for the version GET route.
type VersionGetInput struct {
	auth.MaybeAuthenticatedUser
}
