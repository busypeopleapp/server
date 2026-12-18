package domains

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
)

// AdminLogs records the changes of the domains.
type AdminLogs interface {
	// Create records a new admin log entry.
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Resolver looks up the TXT records proving a domain (net.Resolver).
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}
