package mails

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/pkg/types"
)

// Auth is the subset of the auth handler used to build mails.
type Auth interface {
	// GetOneTimeToken returns a one-time token and its expiry for the given
	// user and usage.
	GetOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
	// GetValidOneTimeToken returns the user's still valid token for the
	// usage, or creates one.
	GetValidOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
}
