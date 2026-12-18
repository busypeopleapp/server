package workspaces

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrRestoreTooLate is returned when restoring a workspace deleted so long
// ago that it is due for the purge.
var ErrRestoreTooLate = errors.New("the workspace was deleted too long ago to be restored")

// Delete deletes a workspace: from now on it is not found for anyone but
// instance admins' listings ([Instance.List]), and the purge job deletes it
// for good once the instance's retention passed. Until then
// [Instance.Restore] brings it back as it was.
//
// It publishes WorkspaceDeleted and records an admin log entry in its
// transaction, then drops the workspace's caches. Deleting a workspace
// already deleted changes nothing; an unknown one is [ErrNoSuchWorkspace].
// `admin` is the acting instance admin, nil for the system.
func (i *Instance) Delete(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	row, err := q.SoftDeleteWorkspace(ctx, id)
	if db.IsErrNotFound(err) {
		return i.checkDeleted(ctx, q, id, true)
	}
	if err != nil {
		i.logger.Warn("failed to delete workspace", zap.String("id", id.String()), zap.Error(err))
		return db.Error(err)
	}

	if _, err = i.broker.Publish(ctx, broker.ChannelNormal, messages.NewWorkspaceDeleted(id),
		broker.WithTX(tx[0])); err != nil {
		return fmt.Errorf("failed to publish workspace deleted message: %w", err)
	}
	if err = i.logWorkspaceAction(ctx, tx[0], id, repository.AdminLogActionDelete, admin); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}

	i.forgetWorkspace(ctx, row)
	return nil
}

// Restore brings back a deleted workspace as it was when deleted, as long
// as it is not due for the purge ([Instance.PurgeBefore]): a later one is
// [ErrRestoreTooLate], since the purge may be deleting its files. It
// publishes WorkspaceUpdated and records an admin log entry (an update) in
// its transaction. Restoring a workspace in use changes nothing; an
// unknown or purged one is [ErrNoSuchWorkspace]. `admin` is the acting
// instance admin, nil for the system.
func (i *Instance) Restore(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) (Workspace, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	ownsTx := ownTx != nil
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	since, err := i.PurgeBefore(ctx, time.Now())
	if err != nil {
		return nil, err
	}

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	row, err := q.RestoreWorkspace(ctx, &repository.RestoreWorkspaceParams{ID: id, Since: since})
	restored := err == nil
	switch {
	case db.IsErrNotFound(err):
		if err = i.checkDeleted(ctx, q, id, false); err != nil {
			return nil, err
		}
	case err != nil:
		i.logger.Warn("failed to restore workspace", zap.String("id", id.String()), zap.Error(err))
		return nil, db.Error(err)
	default:
		if err = i.publishWorkspaceUpdated(ctx, tx[0], id); err != nil {
			return nil, err
		}
		if err = i.logWorkspaceAction(ctx, tx[0], id, repository.AdminLogActionUpdate, admin); err != nil {
			return nil, err
		}
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	if restored {
		i.forgetWorkspace(ctx, row)
	}

	getTx := tx
	if ownsTx {
		getTx = nil
	}
	return i.Get(ctx, id, getTx...)
}

// checkDeleted explains why deleting (`deleted` true) or restoring a
// workspace changed no row: nil when it already is in the state asked,
// [ErrNoSuchWorkspace] when it does not exist, [ErrRestoreTooLate] when a
// workspace to restore is due for the purge.
func (i *Instance) checkDeleted(ctx context.Context, q repository.TXQuerier, id types.IDV7, deleted bool) error {
	at, err := q.SelectWorkspaceDeletedAt(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchWorkspace
	}
	if err != nil {
		i.logger.Warn("failed to read whether a workspace is deleted", zap.String("id", id.String()), zap.Error(err))
		return db.Error(err)
	}
	switch {
	case at.Valid == deleted:
		return nil
	case deleted:
		// Restored by a concurrent call between the two queries.
		return fmt.Errorf("workspace %s changed meanwhile", id.String())
	default:
		return ErrRestoreTooLate
	}
}

// forgetWorkspace drops the cached workspace, by identifier and slug.
func (i *Instance) forgetWorkspace(ctx context.Context, row *repository.Workspace) {
	i.cache.Delete(ctx, getWorkspaceIDCacheKey(row.ID))
	i.cache.Delete(ctx, getWorkspaceSlugCacheKey(row.Slug))
}

// logWorkspaceAction records an admin log entry on a workspace.
func (i *Instance) logWorkspaceAction(
	ctx context.Context,
	tx pgx.Tx,
	id types.IDV7,
	action repository.AdminLogAction,
	admin *types.IDV7,
) error {
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       admin,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeWorkspace,
		SubjectID:   id.String(),
	}, tx); err != nil {
		return fmt.Errorf("failed to create admin log entry: %w", err)
	}
	return nil
}
