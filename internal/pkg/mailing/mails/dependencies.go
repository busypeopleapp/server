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

// Project is what the mails about a project say of it: a
// projects.Project. The projects package notifies members, and the
// notifications are mailed from here, so mails cannot import it.
type Project interface {
	ID() types.IDV7
	Name() string
}
