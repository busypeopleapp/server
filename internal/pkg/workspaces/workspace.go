package workspaces

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// Workspace is a workspace instance.
type Workspace interface {
	// BuildLink builds a link in workspace from a relative link.
	BuildLink(ctx context.Context, relativeLink string) (string, error)
	// DeletedAt returns when the workspace was deleted, nil while it is in
	// use. Only instance admins' listings return deleted workspaces.
	DeletedAt() *time.Time
	// Description returns the description of the workspace.
	Description() string
	// ExternalID returns the identifier a SaaS manages the workspace
	// under, nil for a local workspace.
	ExternalID() *string
	// GetMemberInfos gets a user membership information in workspace.
	// If the user is not a member, it returns nil.
	GetMemberInfos(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (*WorkspaceMemberInfos, error)
	// ID returns the ID of the workspace.
	ID() types.IDV7
	// IsAdmin checks if a user is a member of the workspace and admin.
	IsAdmin(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error)
	// IsMember checks if a user is a member of the workspace.
	IsMember(ctx context.Context, user types.IDV7, tx ...pgx.Tx) (bool, error)
	// Name returns the workspace name.
	Name() string
	// NullID returns the ID of the workspace as a types.NullIDV7.
	NullID() types.NullIDV7
	// Owner returns the owner a SaaS named for the workspace, if any.
	Owner() types.NullIDV7
	// Plan returns the quota ID assigned to the workspace, if any.
	Plan() types.NullIDV7
	// Slug returns the slug of the workspace.
	Slug() string
	// State returns what the workspace's members may still do: everything
	// (active), only read (read_only) or only leave with their data
	// (locked). The entry points enforce it.
	State() repository.WorkspaceState
	// Storage returns the storage ID assigned to the workspace, if any.
	// The value is set at creation time and is immutable for the
	// lifetime of the workspace.
	Storage() types.NullIDV7
	// Update updates the workspace and refreshes the instance in place.
	Update(ctx context.Context, params UpdateParams, tx ...pgx.Tx) error
	// URL returns the url of the workspace.
	URL(ctx context.Context) (string, error)
}

// WorkspaceInstance is the concrete implementation of the Workspace interface.
type WorkspaceInstance struct {
	broker   Broker
	cache    cachestore.Storer
	data     repository.Workspace
	db       db.Handler
	plan     types.NullIDV7
	instance *Instance
	logger   *zap.Logger
	settings Settings
}

// WorkspaceFromDB creates a Workspace instance from a repository.Workspace and optional quota.
func (i *Instance) WorkspaceFromDB(data repository.Workspace, quota ...types.NullIDV7) Workspace {
	var q types.NullIDV7
	if len(quota) > 0 {
		q = quota[0]
	}
	return &WorkspaceInstance{
		broker:   i.broker,
		cache:    i.cache,
		data:     data,
		db:       i.db,
		plan:     q,
		settings: i.settings,
		logger: i.logger.
			With(zap.String("workspace_id", data.ID.String())).
			With(zap.String("workspace_slug", data.Slug)),
		instance: i,
	}
}

// ID returns the identifier of the workspace.
func (w *WorkspaceInstance) ID() types.IDV7 {
	return w.data.ID
}

// NullID returns the identifier of the workspace as a nullable value.
func (w *WorkspaceInstance) NullID() types.NullIDV7 {
	return types.NewNullIDV7FromIDV7(&w.data.ID)
}

// Plan returns the quota ID assigned to the workspace, if any.
func (w *WorkspaceInstance) Plan() types.NullIDV7 {
	return w.plan
}

// Storage returns the storage ID assigned to the workspace, if any.
// The value is set at creation time and is immutable for the lifetime
// of the workspace — there is no Update path that touches it.
func (w *WorkspaceInstance) Storage() types.NullIDV7 {
	return w.data.Storage
}

// Slug returns the slug of the workspace.
func (w *WorkspaceInstance) Slug() string {
	return w.data.Slug
}

// State returns the state of the workspace. A workspace cached before the
// state existed is active.
func (w *WorkspaceInstance) State() repository.WorkspaceState {
	if w.data.State == "" {
		return repository.WorkspaceStateActive
	}
	return w.data.State
}

// Name returns the name of the workspace.
func (w *WorkspaceInstance) Name() string {
	return w.data.Name
}

// DeletedAt returns when the workspace was deleted, nil while it is in use.
func (w *WorkspaceInstance) DeletedAt() *time.Time {
	return db.ToTimePTR(w.data.DeletedAt)
}

// Description returns the description of the workspace, or an empty string if unset.
func (w *WorkspaceInstance) Description() string {
	if w.data.Description.Valid {
		return w.data.Description.String
	}
	return ""
}

// ExternalID returns the identifier a SaaS manages the workspace under,
// nil for a local workspace.
func (w *WorkspaceInstance) ExternalID() *string {
	return db.ToStringPTR(w.data.ExternalID)
}

// Owner returns the owner a SaaS named for the workspace, if any.
func (w *WorkspaceInstance) Owner() types.NullIDV7 {
	return w.data.Owner
}

// URL returns the full URL of the workspace.
func (w *WorkspaceInstance) URL(ctx context.Context) (string, error) {
	scheme := "https://"
	insecure, err := w.settings.GetBool(ctx, settings.CommonCategory, settings.CommonInsecureMode)
	if err != nil {
		return "", fmt.Errorf("failed to get insecure mode setting: %w", err)
	}
	if insecure {
		scheme = "http://"
	}

	domain, err := w.settings.GetString(ctx, settings.CommonCategory, settings.CommonAppDomain)
	if err != nil {
		return "", fmt.Errorf("failed to get app domain setting: %w", err)
	}
	return scheme + w.data.Slug + "." + domain, nil
}

// Update updates the workspace via the handler and refreshes the instance in place.
func (w *WorkspaceInstance) Update(ctx context.Context, params UpdateParams, tx ...pgx.Tx) error {
	updated, err := w.instance.Update(ctx, w.data.ID, params, tx...)
	if err != nil {
		return err
	}
	//nolint:errcheck // No need to check type assertion
	w.data = updated.(*WorkspaceInstance).data
	return nil
}

// BuildLink builds an absolute URL from a relative link within this workspace.
func (w *WorkspaceInstance) BuildLink(ctx context.Context, relativeLink string) (string, error) {
	return w.instance.BuildLink(ctx, types.NewNullIDV7FromIDV7(&w.data.ID), relativeLink)
}
