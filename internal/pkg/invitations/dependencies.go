package invitations

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Auth hands out the tokens that let the people invited choose a password.
type Auth interface {
	mails.Auth
}

// Mailing sends the invitations.
type Mailing interface {
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Users reads who invites.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// WorkHours gives the time zone of a member, else of the workspace, else
// of who invites them.
type WorkHours interface {
	LocationOr(ctx context.Context, workspace types.IDV7, zone, fallback *string) (*time.Location, error)
}

// WorkspaceSettings tells whether a workspace uses nicknames.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}
