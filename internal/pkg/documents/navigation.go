package documents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

const (
	// trashJob names the lock of the trash purge job.
	trashJob = "documents.trash"
	// trashPeriod is how often the trash is purged.
	trashPeriod = time.Hour
	// trashBatch is how many trashed items a run reads at most.
	trashBatch = 200
	// versionsJob names the lock of the versions pruning job.
	versionsJob = "documents.versions"
	// trashKindPage and trashKindFolder are the kinds of trashed items.
	trashKindPage   = "page"
	trashKindFolder = "folder"
)

// ErrNotTrashed is returned when purging a page that is not in the trash.
var ErrNotTrashed = errors.New("only trashed pages can be deleted for good")

// RecentDocument is a page a member opened lately.
type RecentDocument struct {
	Document

	OpenedAt time.Time
}

// TrashedItems is the trash of a workspace: pages and the folders trashed
// themselves (not with a parent), latest first.
type TrashedItems struct {
	Documents []Document
	Folders   []Folder
}

// AddFavorite adds a page of a workspace, not trashed, to a member's
// favorites.
func (i *Instance) AddFavorite(ctx context.Context, workspace, user, id types.IDV7) error {
	q := i.db.Write().GetRepository()
	d, err := i.page(ctx, q, workspace, id)
	if err != nil {
		return err
	}
	if d.TrashedAt != nil {
		return ErrTrashed
	}
	if err = q.InsertFavorite(ctx, &repository.InsertFavoriteParams{User: user, Document: id}); err != nil {
		i.logger.Warn("failed to add a favorite", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// RemoveFavorite removes a page from a member's favorites.
func (i *Instance) RemoveFavorite(ctx context.Context, user, id types.IDV7) error {
	if err := i.db.Write().GetRepository().DeleteFavorite(ctx, &repository.DeleteFavoriteParams{
		User: user, Document: id,
	}); err != nil {
		i.logger.Warn("failed to remove a favorite", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// Favorites returns a member's favorite pages of a workspace, not trashed,
// newest first (200 at most). Callers filter what the member still sees.
func (i *Instance) Favorites(ctx context.Context, workspace, user types.IDV7) ([]Document, error) {
	rows, err := i.db.Read().GetRepository().SelectFavoriteDocuments(ctx, &repository.SelectFavoriteDocumentsParams{
		User: user, Workspace: workspace,
	})
	if err != nil {
		i.logger.Warn("failed to list favorites", zap.Error(err))
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, documentFromDB), nil
}

// Opened records a member opened a page of a workspace, keeping their 50
// latest.
func (i *Instance) Opened(ctx context.Context, workspace, user, id types.IDV7) error {
	return i.write(ctx, nil, func(q repository.TXQuerier, _ pgx.Tx) error {
		if _, err := i.page(ctx, q, workspace, id); err != nil {
			return err
		}
		if err := q.UpsertRecent(ctx, &repository.UpsertRecentParams{User: user, Document: id}); err != nil {
			i.logger.Warn("failed to record an opened page", zap.Error(err))
			return db.Error(err)
		}
		if err := q.TrimRecents(ctx, user); err != nil {
			i.logger.Warn("failed to trim opened pages", zap.Error(err))
			return db.Error(err)
		}
		return nil
	})
}

// Recents returns the pages of a workspace a member opened lately, not
// trashed, latest first (50 at most). Callers filter what the member still
// sees.
func (i *Instance) Recents(ctx context.Context, workspace, user types.IDV7) ([]RecentDocument, error) {
	rows, err := i.db.Read().GetRepository().SelectRecentDocuments(ctx, &repository.SelectRecentDocumentsParams{
		User: user, Workspace: workspace,
	})
	if err != nil {
		i.logger.Warn("failed to list opened pages", zap.Error(err))
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, func(r *repository.SelectRecentDocumentsRow) RecentDocument {
		return RecentDocument{Document: documentFromDB(&repository.Document{
			ID: r.ID, Project: r.Project, Name: r.Name, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt, Workspace: r.Workspace, Profile: r.Profile,
			Folder: r.Folder, Rank: r.Rank, Restricted: r.Restricted, TrashedAt: r.TrashedAt, TrashedBy: r.TrashedBy,
			CreatedViaApp: r.CreatedViaApp, CreatedViaAppName: r.CreatedViaAppName,
			UpdatedViaApp: r.UpdatedViaApp, UpdatedViaAppName: r.UpdatedViaAppName,
		}), OpenedAt: r.OpenedAt}
	}), nil
}

// Trashed returns the trash of a workspace (500 pages and folders at
// most). Callers filter what the member manages.
func (i *Instance) Trashed(ctx context.Context, workspace types.IDV7) (TrashedItems, error) {
	q := i.db.Read().GetRepository()
	docs, err := q.SelectTrashedDocuments(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list trashed pages", zap.Error(err))
		return TrashedItems{}, db.Error(err)
	}
	folders, err := q.SelectTrashedFolders(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list trashed folders", zap.Error(err))
		return TrashedItems{}, db.Error(err)
	}
	return TrashedItems{
		Documents: slicesteroid.Map(docs, documentFromDB),
		Folders: slicesteroid.Map(folders, func(f *repository.DocumentsFolder) Folder {
			return folderFromDB(f, false)
		}),
	}, nil
}

// Purge deletes a trashed page of a workspace for good.
func (i *Instance) Purge(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7) error {
	d, err := i.page(ctx, i.db.Read().GetRepository(), workspace, id)
	if err != nil {
		return err
	}
	if d.TrashedAt == nil {
		return ErrNotTrashed
	}
	return i.Delete(ctx, id, actor)
}

// MaxTrashRead is how many trashed pages, and folders, [Instance.Trashed]
// returns at most.
const MaxTrashRead = 500

// Reasons a trashed item is skipped by [Instance.PurgeItems].
const (
	// SkipNotTrashed is an item not in the trash.
	SkipNotTrashed = "not_trashed"
	// SkipGone is an item already deleted.
	SkipGone = "gone"
)

// PurgedItems is what [Instance.PurgeItems] deleted, and skipped.
type PurgedItems struct {
	Documents []types.IDV7
	Folders   []types.IDV7
	Skipped   []SkippedItem
}

// SkippedItem is an item a purge left, and why.
type SkippedItem struct {
	ID types.IDV7
	// Kind is `page` or `folder`.
	Kind   string
	Reason string
}

// PurgeItems deletes trashed pages and folders of a workspace for good,
// pages first: a folder goes with its subfolders and the pages in them.
// Each item goes on its own, so a failure leaves the items before it
// deleted; items not in the trash, or already gone, are skipped. Callers
// check the actor manages them.
func (i *Instance) PurgeItems(
	ctx context.Context,
	workspace types.IDV7,
	documents, folders []types.IDV7,
	actor *types.IDV7,
) (PurgedItems, error) {
	out := PurgedItems{Documents: []types.IDV7{}, Folders: []types.IDV7{}, Skipped: []SkippedItem{}}
	for _, id := range documents {
		err := i.Purge(ctx, workspace, id, actor)
		switch {
		case err == nil:
			out.Documents = append(out.Documents, id)
		case errors.Is(err, ErrNotTrashed):
			out.Skipped = append(out.Skipped, SkippedItem{ID: id, Kind: trashKindPage, Reason: SkipNotTrashed})
		case errors.Is(err, ErrNoSuchDocument):
			out.Skipped = append(out.Skipped, SkippedItem{ID: id, Kind: trashKindPage, Reason: SkipGone})
		default:
			return out, err
		}
	}
	for _, id := range folders {
		err := i.PurgeFolder(ctx, workspace, id, actor)
		switch {
		case err == nil:
			out.Folders = append(out.Folders, id)
		case errors.Is(err, ErrNotTrashed):
			out.Skipped = append(out.Skipped, SkippedItem{ID: id, Kind: trashKindFolder, Reason: SkipNotTrashed})
		case errors.Is(err, ErrNoSuchFolder):
			out.Skipped = append(out.Skipped, SkippedItem{ID: id, Kind: trashKindFolder, Reason: SkipGone})
		default:
			return out, err
		}
	}
	return out, nil
}

// PurgeFolder deletes a trashed folder of a workspace for good, with its
// subfolders and the pages in them (each page as [Instance.Delete] does).
// ErrNotTrashed when it is not in the trash. Emits `folder.deleted`.
func (i *Instance) PurgeFolder(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7) error {
	f, err := i.GetFolder(ctx, workspace, id)
	if err != nil {
		return err
	}
	if f.TrashedAt == nil {
		return ErrNotTrashed
	}
	pages, err := i.db.Read().GetRepository().SelectFolderTreePages(ctx, id)
	if err != nil {
		i.logger.Warn("failed to list the pages of a folder", zap.Error(err))
		return db.Error(err)
	}
	for _, page := range pages {
		if err = i.Delete(ctx, page, actor); err != nil && !errors.Is(err, ErrNoSuchDocument) {
			return err
		}
	}
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if errDelete := q.DeleteFolder(ctx, id); errDelete != nil {
			i.logger.Warn("failed to purge a folder", zap.Error(errDelete))
			return db.Error(errDelete)
		}
		return i.live(ctx, tx, workspace, EventFolderDeleted, folderEvent(id, f.Parent))
	})
}

// PurgeTrash deletes for good the pages and folders trashed longer than
// their workspace's retention ([WorkspaceTrashRetention]). Runs on one
// instance at a time; returns how many it deleted.
func (i *Instance) PurgeTrash(ctx context.Context, now time.Time) (int, error) {
	purged := 0
	_, err := db.RunExclusive(ctx, i.db, trashJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		rows, err := q.SelectExpiredTrash(ctx, &repository.SelectExpiredTrashParams{
			Before: now.Add(-24 * time.Hour), Limit: trashBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list expired trash", zap.Error(err))
			return db.Error(err)
		}
		retention := map[types.IDV7]time.Duration{}
		for _, r := range rows {
			keep, ok := retention[r.Workspace]
			if !ok {
				days, errDays := i.workspaceSettings.Int(ctx, r.Workspace, WorkspaceTrashRetention)
				if errDays != nil {
					return fmt.Errorf("failed to read the trash retention: %w", errDays)
				}
				keep = time.Duration(days) * 24 * time.Hour
				retention[r.Workspace] = keep
			}
			if r.TrashedAt.After(now.Add(-keep)) {
				continue
			}
			if err = i.purgeItem(ctx, q, tx, r.Kind, r.ID); err != nil {
				return err
			}
			purged++
		}
		return nil
	})
	return purged, err
}

// PruneVersions deletes the oldest versions of the documents keeping more
// than their workspace's [WorkspaceVersionsKept], never a co-editing
// snapshot. Runs on one instance at a time; returns how many it deleted.
func (i *Instance) PruneVersions(ctx context.Context) (int64, error) {
	var pruned int64
	_, err := db.RunExclusive(ctx, i.db, versionsJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		rows, err := q.SelectVersionHeavyDocuments(ctx, &repository.SelectVersionHeavyDocumentsParams{
			MinKept: MinVersionsKept, Limit: trashBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list documents to prune", zap.Error(err))
			return db.Error(err)
		}
		kept := map[types.IDV7]int64{}
		for _, r := range rows {
			n, errPrune := i.pruneDocument(ctx, q, r, kept)
			if errPrune != nil {
				return errPrune
			}
			pruned += n
		}
		return nil
	})
	return pruned, err
}

// pruneDocument deletes the oldest versions of a document beyond its
// workspace's versions kept (read once per workspace), never its co-editing
// snapshot.
func (i *Instance) pruneDocument(
	ctx context.Context,
	q repository.TXQuerier,
	r *repository.SelectVersionHeavyDocumentsRow,
	kept map[types.IDV7]int64,
) (int64, error) {
	keep, ok := kept[r.Workspace]
	if !ok {
		var err error
		if keep, err = i.workspaceSettings.Int(ctx, r.Workspace, WorkspaceVersionsKept); err != nil {
			return 0, fmt.Errorf("failed to read the versions kept: %w", err)
		}
		kept[r.Workspace] = keep
	}
	upTo := r.Latest - int32(keep)
	if r.SnapshotVersion.Valid {
		upTo = min(upTo, r.SnapshotVersion.Int32-1)
	}
	if r.Versions <= keep || upTo < 1 {
		return 0, nil
	}
	n, err := q.DeleteVersionsUpTo(ctx, &repository.DeleteVersionsUpToParams{Document: r.ID, UpTo: upTo})
	if err != nil {
		i.logger.Warn("failed to prune versions", zap.Error(err))
		return 0, db.Error(err)
	}
	return n, nil
}

// purgeItem deletes a trashed page or folder for good.
func (i *Instance) purgeItem(ctx context.Context, q repository.TXQuerier, tx pgx.Tx, kind string, id types.IDV7) error {
	switch kind {
	case trashKindPage:
		if err := i.Delete(ctx, id, nil, tx); err != nil && !errors.Is(err, ErrNoSuchDocument) {
			return err
		}
	case trashKindFolder:
		if err := q.DeleteFolder(ctx, id); err != nil {
			i.logger.Warn("failed to purge a folder", zap.Error(err))
			return db.Error(err)
		}
	}
	return nil
}

// runTrashJob purges the trash and prunes versions every [trashPeriod]
// until the module stops.
func (i *Instance) runTrashJob() {
	t := time.NewTicker(trashPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.PurgeTrash(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("trash purge job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("purged trash", zap.Int("count", n))
			}
			if n, err := i.PruneVersions(i.runningCtx); err != nil {
				i.logger.Warn("versions pruning job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("pruned versions", zap.Int64("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}
