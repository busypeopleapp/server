package saas

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Auth gives the activation link of an invited owner.
type Auth interface {
	GetValidOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
}

// Integrations adds an integration to a managed workspace and sets it up.
type Integrations interface {
	Put(ctx context.Context, workspace types.IDV7, manifestURL string) (integrations.Integration, bool, error)
}

// Plans creates, changes and deletes the managed plans.
type Plans interface {
	Create(ctx context.Context, params plans.CreateParams, tx ...pgx.Tx) (*plans.Plan, error)
	Delete(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plans.Plan, error)
	GetByExternalID(ctx context.Context, externalID string, tx ...pgx.Tx) (*plans.Plan, error)
	Update(ctx context.Context, id types.IDV7, params plans.UpdateParams, tx ...pgx.Tx) (*plans.Plan, error)
	WorkspacesCount(ctx context.Context, plan types.IDV7) (int64, error)
}

// Settings reads the SaaS switch and public keys, and the instance's address.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// Users finds or creates the account of a workspace owner.
type Users interface {
	Create(ctx context.Context, params users.CreateParams, tx ...pgx.Tx) (users.User, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
	GetByEmail(ctx context.Context, email string, tx ...pgx.Tx) (users.User, error)
}

// Workspaces creates, changes and deletes the managed workspaces, and
// makes their owner a member.
type Workspaces interface {
	AddMember(ctx context.Context, params workspaces.AddMemberParams, tx ...pgx.Tx) error
	CheckSlug(ctx context.Context, slug string, tx ...pgx.Tx) error
	Create(ctx context.Context, params workspaces.CreateParams, tx ...pgx.Tx) (workspaces.Workspace, error)
	Delete(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	GetByExternalID(ctx context.Context, externalID string, tx ...pgx.Tx) (workspaces.Workspace, error)
	RemoveMember(ctx context.Context, workspace, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	Restore(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	SetAdmin(ctx context.Context, workspace types.NullIDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	SetOwner(ctx context.Context, workspace workspaces.Workspace, owner types.NullIDV7, tx ...pgx.Tx) error
	Update(
		ctx context.Context,
		id types.IDV7,
		params workspaces.UpdateParams,
		tx ...pgx.Tx,
	) (workspaces.Workspace, error)
}

// WorkspaceSettings tells which settings of a workspace a plan would cut.
type WorkspaceSettings interface {
	Cuts(
		ctx context.Context,
		workspace types.IDV7,
		before, after plans.Entitlements,
	) ([]workspacesettings.Cut, error)
}
