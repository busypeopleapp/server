package workspaces

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// UpdateParams holds the parameters for updating a workspace.
//
// Storage may only be set when the workspace currently has none: the
// NULL → id transition is allowed exactly once, and any attempt to
// overwrite an existing storage assignment is rejected with
// ErrStorageAlreadySet (a separate migration tool handles moves
// between storages). Pass a zero NullIDV7 to leave the assignment
// untouched.
type UpdateParams struct {
	Name        *string
	Slug        *string
	Description *string
	Plan        types.NullIDV7
	RemovePlan  bool
	// Storage attaches a storage to a workspace that has none. Ignored
	// when not Valid. Setting it on a workspace that already has a
	// storage returns ErrStorageAlreadySet; pointing at a non-existent
	// storage returns ErrInvalidStorage.
	Storage types.NullIDV7
	// State changes what the workspace's members may still do; nil leaves
	// it unchanged. Only instance admins set it.
	State *repository.WorkspaceState
	// Locale is the workspace's new default language, stored as its
	// `workspace.default_locale` setting; empty leaves it unchanged. An
	// unsupported one is ErrInvalidLocale.
	Locale repository.Locale
	// Admin is the acting admin recorded on the audit log entry.
	// nil records a system-initiated event. The REST layer typically sets this
	// from the authenticated context (`authctx.GetUserID(ctx)`).
	Admin *types.IDV7
}

// Update updates a workspace, publishes a WorkspaceUpdated broker message
// and records an admin log entry — all within a single transaction. On
// success, the workspace caches are invalidated. If the caller passes an
// existing tx, it is reused (the caller owns commit).
func (i *Instance) Update(ctx context.Context, id types.IDV7, params UpdateParams, tx ...pgx.Tx) (Workspace, error) {
	if err := i.validateUpdate(params); err != nil {
		return nil, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	ownsTx := ownTx != nil
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	updated, err := i.updateWorkspaceRow(ctx, q, id, params)
	if err != nil {
		return nil, err
	}

	if params.Storage.Valid {
		// updated.Storage is the current value — UpdateWorkspace doesn't
		// touch the column, so we can decide here whether the assignment
		// is allowed. The SQL guard below would also catch it, but that
		// path can't tell us why no row was affected.
		if updated.Storage.Valid {
			return nil, ErrStorageAlreadySet
		}
		if err = i.assignWorkspaceStorage(ctx, q, id, params.Storage); err != nil {
			return nil, err
		}
		updated.Storage = params.Storage
	}

	quotaChanged := params.Plan.Valid || params.RemovePlan
	if quotaChanged {
		quota := params.Plan
		if params.RemovePlan {
			quota = types.NullIDV7{}
		}
		if err = i.changeWorkspacePlan(ctx, q, tx[0], id, quota); err != nil {
			return nil, err
		}
	}

	if err = i.publishUpdate(ctx, tx[0], updated, params.State != nil); err != nil {
		return nil, err
	}

	if err = i.logWorkspaceAction(ctx, tx[0], id, repository.AdminLogActionUpdate, params.Admin); err != nil {
		return nil, err
	}

	if err = i.setLocale(ctx, tx[0], id, params.Locale, params.Admin); err != nil {
		return nil, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}

	i.forgetUpdated(ctx, updated, quotaChanged, params.Locale != "")

	getTx := tx
	if ownsTx {
		getTx = nil
	}
	ws, err := i.Get(ctx, id, getTx...)
	if err != nil {
		return nil, fmt.Errorf("failed to get workspace after update: %w", err)
	}

	return ws, nil
}

// forgetUpdated drops what is cached of an updated workspace: itself, its
// plan and its settings when they changed.
func (i *Instance) forgetUpdated(ctx context.Context, updated *repository.Workspace, plan, settings bool) {
	i.cache.Delete(ctx, getWorkspaceIDCacheKey(updated.ID))
	i.cache.Delete(ctx, getWorkspaceSlugCacheKey(updated.Slug))
	if plan {
		i.plans.ForgetWorkspace(ctx, updated.ID)
	}
	if settings {
		i.wsSettings.Forget(ctx, updated.ID)
	}
}

// assignWorkspaceStorage runs the guarded SetWorkspaceStorage SQL. The
// caller has already confirmed the workspace currently has no storage,
// so a zero rows-affected return here can only mean a concurrent writer
// got there first — surface that as ErrStorageAlreadySet too.
func (i *Instance) assignWorkspaceStorage(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	storage types.NullIDV7,
) error {
	rows, err := q.SetWorkspaceStorage(ctx, &repository.SetWorkspaceStorageParams{
		ID:      id,
		Storage: storage,
	})
	if db.IsForeignKeyViolation(err) {
		return ErrInvalidStorage
	}
	if err != nil {
		i.logger.Warn("failed to set workspace storage", zap.String("id", id.String()), zap.Error(err))
		return db.Error(err)
	}
	if rows == 0 {
		return ErrStorageAlreadySet
	}
	return nil
}

// publishUpdate publishes WorkspaceUpdated and, when the state was set,
// WorkspaceStateChanged for the workspace's sockets.
func (i *Instance) publishUpdate(ctx context.Context, tx pgx.Tx, updated *repository.Workspace, stateSet bool) error {
	if err := i.publishWorkspaceUpdated(ctx, tx, updated.ID); err != nil {
		return err
	}
	if !stateSet {
		return nil
	}
	if _, err := i.broker.Publish(ctx, broker.ChannelChat,
		&messages.WorkspaceStateChanged{WorkspaceID: updated.ID, State: string(updated.State)},
		broker.WithTX(tx), broker.WithRoutingKey(updated.ID.String()),
	); err != nil {
		return fmt.Errorf("failed to publish workspace state changed message: %w", err)
	}
	return nil
}

func (i *Instance) publishWorkspaceUpdated(ctx context.Context, tx pgx.Tx, id types.IDV7) error {
	if _, err := i.broker.Publish(
		ctx,
		broker.ChannelNormal,
		messages.NewWorkspaceUpdated(id),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish workspace updated message: %w", err)
	}
	return nil
}

// updateWorkspaceRow runs the UpdateWorkspace query for `params` and
// maps a slug collision to [ErrUsedSlug] and a missing or deleted
// workspace to [ErrNoSuchWorkspace].
func (i *Instance) updateWorkspaceRow(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	params UpdateParams,
) (*repository.Workspace, error) {
	updated, err := q.UpdateWorkspace(ctx, &repository.UpdateWorkspaceParams{
		ID:          id,
		Name:        db.FromStringPTR(params.Name),
		Slug:        db.FromStringPTR(params.Slug),
		Description: db.FromStringPTR(params.Description),
		State:       nullState(params.State),
	})
	if db.IsUniqueViolation(err) {
		return nil, ErrUsedSlug
	}
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchWorkspace
	}
	if err != nil {
		i.logger.Warn("failed to update workspace", zap.String("id", id.String()), zap.Error(err))
		return nil, fmt.Errorf("failed to update workspace: %w", err)
	}
	return updated, nil
}

// nullState converts an optional state, nil leaving it unchanged.
func nullState(state *repository.WorkspaceState) repository.NullWorkspaceState {
	if state == nil {
		return repository.NullWorkspaceState{}
	}
	return repository.NullWorkspaceState{WorkspaceState: *state, Valid: true}
}

// validateUpdate checks a new slug and state (nil means no change), and a
// new locale (empty means no change).
func (i *Instance) validateUpdate(params UpdateParams) error {
	if params.State != nil && !params.State.Valid() {
		return ErrInvalidState
	}
	if params.Locale != "" && !params.Locale.Valid() {
		return ErrInvalidLocale
	}
	if params.Slug == nil {
		return nil
	}
	return i.validateSlug(*params.Slug)
}
