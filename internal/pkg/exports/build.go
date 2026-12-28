package exports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

const (
	// NotificationReady tells the requester their archive is ready.
	NotificationReady = "workspace.export_ready"
	// NotificationFailed tells the requester their export failed.
	NotificationFailed = "workspace.export_failed"
	// buildJob names the lock of the build job, so one server builds at a
	// time.
	buildJob = "workspaces.exports"
	// buildBatch is how many exports one run builds at most: the next run
	// takes the rest.
	buildBatch = 5
)

var (
	// errWorkspaceGone is the error of an export whose workspace was
	// deleted before it was built.
	errWorkspaceGone = errors.New("the workspace was deleted")
	// errSuperseded is the error of an attempt whose export is not pending
	// any more, or was claimed by a later attempt.
	errSuperseded = errors.New("another attempt took over the export")
	// errUnknownCommit is the error of an export that may be ready or not:
	// the commit failed, maybe only its answer.
	errUnknownCommit = errors.New("the export may be ready")
)

// BuildOnce builds the pending exports, oldest first, each on its own: one
// failing counts an attempt and is left to the next run without holding
// back the others. Runs on one server at a time; returns how many it
// built. Exported so tests can drive a run without the ticker.
func (i *Instance) BuildOnce(ctx context.Context) (int, error) {
	built := 0
	_, err := db.RunExclusive(ctx, i.db, buildJob, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := i.db.Write().GetRepository().WithTx(tx).SelectPendingWorkspaceExports(ctx, buildBatch)
		if err != nil {
			i.logger.Warn("failed to list the exports", zap.Error(err))
			return db.Error(err)
		}
		for _, row := range rows {
			e := FromDB(row)
			if err = i.Build(ctx, e); err != nil {
				i.logger.Warn("failed to build an export", zap.String("export", e.ID.String()), zap.Error(err))
				if !errors.Is(err, errSuperseded) {
					i.attemptFailed(ctx, e)
				}
				continue
			}
			built++
		}
		return nil
	})
	return built, err
}

// Build builds an export's archive into the storage (the workspace's,
// else the default one), marks it ready and tells its requester: a mail,
// and a notification while they are a member of the workspace. Runs
// outside the job's transaction (which only holds the lock).
//
// Another server may build the same export meanwhile: the lock goes with
// its connection, which does not stop the build. So each attempt writes to
// a path of its own, that it claims first, and never deletes the archive
// of a ready export.
func (i *Instance) Build(ctx context.Context, e Export) error {
	if !e.Workspace.Valid {
		return errWorkspaceGone
	}
	storageID, drv, err := i.driverFor(ctx, e.Workspace.IDV7)
	if err != nil {
		return err
	}
	requester, err := i.users.Get(ctx, e.RequestedBy)
	if err != nil {
		return fmt.Errorf("failed to get the requester: %w", err)
	}
	path := fmt.Sprintf("exports/%s/%s-%s.zip", e.Workspace.IDV7, e.ID, types.NewIDV7Random())
	if err = i.claim(ctx, e, storageID, path); err != nil {
		return err
	}
	size, err := put(ctx, drv, path, func(w io.Writer) error {
		return i.writeArchive(ctx, w, e, requester)
	})
	if err != nil {
		_ = drv.Delete(context.WithoutCancel(ctx), path)
		return fmt.Errorf("failed to write the archive: %w", err)
	}

	if err = i.markReady(ctx, e, storageID, path, size); err != nil {
		// Unless it may be ready: the next attempt or the cleanup deletes
		// the object if it is not.
		if !errors.Is(err, errUnknownCommit) {
			_ = drv.Delete(context.WithoutCancel(ctx), path)
		}
		return err
	}
	ExportsReadyTotal.Inc()
	i.logger.Info("built a member's data export", zap.String("export", e.ID.String()), zap.Int64("bytes", size))
	return nil
}

// claim records the path an attempt is about to write to, and deletes what
// the previous attempt left (a crashed one could not). Returns
// [errSuperseded] when the export is not pending any more.
func (i *Instance) claim(ctx context.Context, e Export, storageID types.IDV7, path string) error {
	previous, err := i.db.Write().GetRepository().ClaimWorkspaceExport(ctx, &repository.ClaimWorkspaceExportParams{
		ID: e.ID, StorageID: storageID, ObjectPath: path,
	})
	if db.IsErrNotFound(err) {
		return errSuperseded
	}
	if err != nil {
		return fmt.Errorf("failed to claim the export: %w", db.Error(err))
	}
	if !previous.Storage.Valid || !previous.Path.Valid {
		return nil
	}
	drv, err := i.storage.Driver(previous.Storage.IDV7)
	if err == nil {
		err = drv.Delete(ctx, previous.Path.String)
	}
	if err != nil {
		i.logger.Warn("failed to delete the archive of a previous attempt", zap.String("export", e.ID.String()),
			zap.String("path", previous.Path.String), zap.Error(err))
	}
	return nil
}

// markReady marks an export ready, and tells its requester, in one
// transaction. Returns [errSuperseded] when another attempt took over, and
// [errUnknownCommit] when the export may be ready or not.
func (i *Instance) markReady(ctx context.Context, e Export, storageID types.IDV7, path string, size int64) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	row, err := i.db.Write().GetRepository().WithTx(tx[0]).MarkWorkspaceExportReady(ctx,
		&repository.MarkWorkspaceExportReadyParams{
			ID: e.ID, StorageID: storageID, ObjectPath: path, SizeBytes: size,
			ExpiresAt: time.Now().Add(Lifetime),
		})
	if db.IsErrNotFound(err) {
		return errSuperseded
	}
	if err != nil {
		return fmt.Errorf("failed to mark the export ready: %w", db.Error(err))
	}
	if err = i.tell(ctx, tx[0], FromDB(row), true); err != nil {
		return err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return fmt.Errorf("%w: %w", errUnknownCommit, err)
	}
	return nil
}

// attemptFailed counts a failed build; at the last attempt the export is
// failed and its requester told. Errors are logged: the next run tries
// again.
func (i *Instance) attemptFailed(ctx context.Context, e Export) {
	ExportsAttemptFailuresTotal.Inc()
	ctx = context.WithoutCancel(ctx)
	ownTx, tx, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		i.logger.Warn("failed to count a failed export", zap.Error(err))
		return
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	row, err := i.db.Write().GetRepository().WithTx(tx[0]).MarkWorkspaceExportAttemptFailed(ctx,
		&repository.MarkWorkspaceExportAttemptFailedParams{ID: e.ID, MaxAttempts: MaxAttempts})
	if err != nil {
		i.logger.Warn("failed to count a failed export", zap.Error(err))
		return
	}
	failed := FromDB(row)
	if failed.Status == StatusFailed {
		if err = i.tell(ctx, tx[0], failed, false); err != nil {
			i.logger.Warn("failed to tell of a failed export", zap.Error(err))
			return
		}
		ExportsFailedTotal.Inc()
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		i.logger.Warn("failed to count a failed export", zap.Error(err))
	}
}

// tell tells an export's requester it is ready (or failed): a mail when
// mailing is on, and a notification while they are an active member of
// the workspace.
func (i *Instance) tell(ctx context.Context, tx pgx.Tx, e Export, ready bool) error {
	member := false
	if e.Workspace.Valid {
		var err error
		if member, err = i.db.Write().GetRepository().WithTx(tx).SelectExportActiveMember(ctx,
			&repository.SelectExportActiveMemberParams{
				Workspace: e.Workspace.IDV7,
				UserID:    e.RequestedBy,
			}); err != nil {
			return fmt.Errorf("failed to check the requester's membership: %w", db.Error(err))
		}
	}
	if member {
		kind := NotificationReady
		if !ready {
			kind = NotificationFailed
		}
		data, _ := json.Marshal(map[string]string{"export": e.ID.String()})
		if _, err := i.notifications.Notify(ctx, tx, notifications.NotifyParams{
			Workspace: e.Workspace.IDV7, Users: []types.IDV7{e.RequestedBy}, Kind: kind, Data: data,
		}); err != nil {
			return fmt.Errorf("failed to notify the requester: %w", err)
		}
	}
	if !i.mailing.Enabled(ctx) {
		return nil
	}
	user, err := i.users.Get(ctx, e.RequestedBy, tx)
	if err != nil {
		return fmt.Errorf("failed to get the requester: %w", err)
	}
	params := mails.WorkspaceExportParams{WorkspaceName: e.WorkspaceName, Own: e.User == e.RequestedBy}
	if member {
		params.Workspace = e.Workspace
	}
	build := mails.WorkspaceExportFailed
	if ready {
		params.ExpiresAt = *e.ExpiresAt
		build = mails.WorkspaceExportReady
	}
	msg, err := build(ctx, user, params)
	if err != nil {
		return fmt.Errorf("failed to build the mail: %w", err)
	}
	if _, err = i.mailing.NewMail(ctx, msg, tx); err != nil {
		return fmt.Errorf("failed to queue the mail: %w", err)
	}
	return nil
}

// driverFor returns the storage an archive of a workspace goes to: the
// workspace's own, else the default one, so that members of a workspace
// that takes no file can still get their data.
func (i *Instance) driverFor(ctx context.Context, workspace types.IDV7) (types.IDV7, storer.Driver, error) {
	w, err := i.workspaces.Get(ctx, workspace)
	if err != nil {
		return types.IDV7{}, nil, fmt.Errorf("failed to get the workspace: %w", err)
	}
	if assigned := w.Storage(); assigned.Valid {
		drv, errDriver := i.storage.Driver(assigned.IDV7)
		if errDriver != nil {
			return types.IDV7{}, nil, fmt.Errorf("workspace storage: %w", errDriver)
		}
		return assigned.IDV7, drv, nil
	}
	id, drv, err := i.storage.DefaultDriver(ctx)
	if err != nil {
		return types.IDV7{}, nil, fmt.Errorf("default storage: %w", err)
	}
	return id, drv, nil
}

// put streams what write writes to the storage at path, as it is written,
// and returns its size.
func put(ctx context.Context, drv storer.Driver, path string, write func(io.Writer) error) (int64, error) {
	pr, pw := io.Pipe()
	counter := &countingWriter{w: pw}
	done := make(chan error, 1)
	go func() {
		err := write(counter)
		_ = pw.CloseWithError(err)
		done <- err
	}()
	putErr := drv.Put(ctx, path, pr)
	if putErr != nil {
		_ = pr.CloseWithError(putErr)
	} else {
		_ = pr.Close()
	}
	writeErr := <-done
	if writeErr != nil {
		return 0, writeErr
	}
	if putErr != nil {
		return 0, putErr
	}
	return counter.n, nil
}

// countingWriter counts the bytes written through it.
type countingWriter struct {
	w io.Writer
	n int64
}

// Write writes p, counting it.
func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
