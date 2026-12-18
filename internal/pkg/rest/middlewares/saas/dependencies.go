package saas

import "context"

// Verifier checks the SaaS tokens.
type Verifier interface {
	Verify(ctx context.Context, token string) error
}
