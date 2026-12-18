package validations

import (
	"context"
)

// Auth is the subset of the auth handler used by the validations resource.
type Auth interface {
	PasswordScore(ctx context.Context, password string) (float32, error)
}
