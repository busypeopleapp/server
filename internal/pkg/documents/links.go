package documents

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrHomeFolder is returned when linking a page into its own home
	// folder, which already holds it.
	ErrHomeFolder = errors.New("the page already lives in this folder")
	// ErrProjectLink is returned when unlinking a page from the folder of
	// a project it is linked to: unlink the project instead.
	ErrProjectLink = errors.New("the page is in this folder through its project link")
	// ErrLastOwner is returned when removing the last owner of a page.
	ErrLastOwner = errors.New("a page keeps at least one owner")
	// ErrInvalidOwner is returned when an owner is not an active member of
	// the workspace.
	ErrInvalidOwner = errors.New("owners are active members of the workspace")
	// ErrInvalidLink is returned when a project or task is not in the
	// page's workspace.
	ErrInvalidLink = errors.New("not in the page's workspace")
)

// Move moves a page to another home folder (null: the root), at a
// position among its new siblings. It stays linked into the folders of its
// projects.
func (i *Instance) Move(
	ctx context.Context,
	workspace, id types.IDV7,
	folder types.NullIDV7,
	position Position,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Document, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Document{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	current, err := i.changeablePage(ctx, q, workspace, id)
	if err != nil {
		return Document{}, err
	}
	if _, err = i.writableDepth(ctx, q, workspace, folder); err != nil {
		return Document{}, err
	}
	rank, err := i.rankAt(ctx, q, workspace, folder, id, position)
	if err != nil {
		return Document{}, err
	}
	row, err := q.MoveDocument(ctx, &repository.MoveDocumentParams{ID: id, Folder: folder, Rank: rank})
	if err != nil {
		i.logger.Warn("failed to move document", zap.Error(err))
		return Document{}, db.Error(err)
	}
	d := documentFromDB(row)
	if err = i.syncProjectFolderLinks(ctx, q, d, actor); err != nil {
		return Document{}, err
	}
	if err = i.publishDocumentUpdated(ctx, tx[0], d, integrationevents.ChangeLocation); err != nil {
		return Document{}, err
	}
	if err = i.live(ctx, tx[0], workspace, EventDocumentMoved, documentEvent(id, current.Folder, folder)); err != nil {
		return Document{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Document{}, err
	}
	return d, nil
}

// MoveLink moves where a linked page shows in a folder it is linked into.
func (i *Instance) MoveLink(
	ctx context.Context,
	workspace, id, folder types.IDV7,
	position Position,
	tx ...pgx.Tx,
) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		f := types.NewNullIDV7FromIDV7(&folder)
		if _, err := i.writableDepth(ctx, q, workspace, f); err != nil {
			return err
		}
		rank, err := i.rankAt(ctx, q, workspace, f, id, position)
		if err != nil {
			return err
		}
		if err = q.UpdateFolderLinkRank(ctx, &repository.UpdateFolderLinkRankParams{
			Document: id, Folder: folder, Rank: rank,
		}); err != nil {
			i.logger.Warn("failed to move document link", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, workspace, EventLinkMoved, documentEvent(id, f))
	})
}

// Trash moves a page to the trash.
func (i *Instance) Trash(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if _, err = i.changeablePage(ctx, q, workspace, id); err != nil {
		return err
	}
	row, err := q.SetDocumentTrashed(ctx, &repository.SetDocumentTrashedParams{
		ID: id, Trashed: true, By: types.NewNullIDV7FromIDV7(actor),
	})
	if err != nil {
		i.logger.Warn("failed to trash document", zap.Error(err))
		return db.Error(err)
	}
	d := documentFromDB(row)
	if err = i.recordActivity(ctx, tx[0], d, repository.ProjectActivityActionDelete, actor); err != nil {
		return err
	}
	if err = i.publishDocumentUpdated(ctx, tx[0], d, integrationevents.ChangeTrashed); err != nil {
		return err
	}
	if err = i.live(ctx, tx[0], workspace, EventDocumentTrashed, documentEvent(id, d.Folder)); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// Restore brings a page back from the trash, into its home folder, or at
// the root when that folder is gone or trashed.
func (i *Instance) Restore(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (Document, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Document{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	d, err := i.page(ctx, q, workspace, id)
	if err != nil {
		return Document{}, err
	}
	if d.TrashedAt == nil {
		return d, nil
	}
	folder := d.Folder
	if _, errFolder := i.writableDepth(ctx, q, workspace, folder); errFolder != nil {
		folder = types.NullIDV7{}
	}
	row, err := q.SetDocumentTrashed(ctx, &repository.SetDocumentTrashedParams{ID: id, Folder: folder})
	if err != nil {
		i.logger.Warn("failed to restore document", zap.Error(err))
		return Document{}, db.Error(err)
	}
	restored := documentFromDB(row)
	if err = i.publishDocumentUpdated(ctx, tx[0], restored, integrationevents.ChangeRestored); err != nil {
		return Document{}, err
	}
	if err = i.live(ctx, tx[0], workspace, EventDocumentRestored, documentEvent(id, restored.Folder)); err != nil {
		return Document{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Document{}, err
	}
	return restored, nil
}

// LinkFolder links a page into a folder other than its home, last of it.
func (i *Instance) LinkFolder(
	ctx context.Context,
	workspace, id, folder types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		d, err := i.changeablePage(ctx, q, workspace, id)
		if err != nil {
			return err
		}
		if d.Folder.Valid && d.Folder.IDV7 == folder {
			return ErrHomeFolder
		}
		f := types.NewNullIDV7FromIDV7(&folder)
		if _, err = i.writableDepth(ctx, q, workspace, f); err != nil {
			return err
		}
		if err = i.insertFolderLink(ctx, q, d, folder, actor); err != nil {
			return err
		}
		return i.live(ctx, tx, workspace, EventLinkAdded, documentEvent(id, f))
	})
}

// UnlinkFolder removes a page's link from a folder. A link a project gave
// goes with the project link ([Instance.UnlinkProject]).
func (i *Instance) UnlinkFolder(ctx context.Context, workspace, id, folder types.IDV7, tx ...pgx.Tx) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		f, err := q.SelectFolder(ctx, &repository.SelectFolderParams{ID: folder, Workspace: workspace})
		if db.IsErrNotFound(err) {
			return ErrNoSuchFolder
		}
		if err != nil {
			i.logger.Warn("failed to get folder", zap.Error(err))
			return db.Error(err)
		}
		if f.DocumentsFolder.Project.Valid {
			linked, errLinked := q.SelectDocumentProjects(ctx, id)
			if errLinked != nil {
				i.logger.Warn("failed to read document projects", zap.Error(errLinked))
				return db.Error(errLinked)
			}
			if slices.Contains(linked, f.DocumentsFolder.Project.IDV7) {
				return ErrProjectLink
			}
		}
		if _, err = q.DeleteFolderLink(
			ctx,
			&repository.DeleteFolderLinkParams{Document: id, Folder: folder},
		); err != nil {
			i.logger.Warn("failed to unlink document from folder", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, workspace, EventLinkRemoved, documentEvent(id, types.NewNullIDV7FromIDV7(&folder)))
	})
}

// LinkProject links a page to a project of its workspace, which shows it
// in the project's folder and lets the project's members view it. The
// project must not be archived.
func (i *Instance) LinkProject(
	ctx context.Context,
	workspace, id, project types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	d, err := i.changeablePage(ctx, q, workspace, id)
	if err != nil {
		return err
	}
	if err = i.writableProject(ctx, workspace, project, tx...); err != nil {
		return err
	}
	n, err := q.InsertDocumentProject(ctx, &repository.InsertDocumentProjectParams{
		Document: id, Project: project, CreatedBy: types.NewNullIDV7FromIDV7(actor),
	})
	if err != nil {
		i.logger.Warn("failed to link document to project", zap.Error(err))
		return db.Error(err)
	}
	if n > 0 {
		if err = i.syncProjectFolderLinks(ctx, q, d, actor); err != nil {
			return err
		}
		if err = i.insertProjectLinkEntry(ctx, q, d, project, actor); err != nil {
			return err
		}
		if err = i.recordActivity(ctx, tx[0], d, repository.ProjectActivityActionUpdate, actor); err != nil {
			return err
		}
		if err = i.liveProjectLink(ctx, q, tx[0], d, project); err != nil {
			return err
		}
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// UnlinkProject unlinks a page from a project, and from its folder unless
// the page lives there. The project's members lose the view the link gave.
func (i *Instance) UnlinkProject(ctx context.Context, workspace, id, project types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	if _, err = i.changeablePage(ctx, q, workspace, id); err != nil {
		return err
	}
	if err = i.writableProject(ctx, workspace, project, tx...); err != nil {
		return err
	}
	if _, err = q.DeleteDocumentProject(ctx, &repository.DeleteDocumentProjectParams{
		Document: id, Project: project,
	}); err != nil {
		i.logger.Warn("failed to unlink document from project", zap.Error(err))
		return db.Error(err)
	}
	if err = q.DeleteProjectLinkAccessEntries(ctx, &repository.DeleteProjectLinkAccessEntriesParams{
		Document: types.NewNullIDV7FromIDV7(&id), PrincipalProject: types.NewNullIDV7FromIDV7(&project),
	}); err != nil {
		i.logger.Warn("failed to drop the project link access", zap.Error(err))
		return db.Error(err)
	}
	folder, err := q.SelectProjectFolder(ctx, project)
	levels := []types.NullIDV7{}
	if err == nil {
		levels = append(levels, types.NewNullIDV7FromIDV7(&folder.ID))
		if _, err = q.DeleteFolderLink(
			ctx,
			&repository.DeleteFolderLinkParams{Document: id, Folder: folder.ID},
		); err != nil {
			i.logger.Warn("failed to unlink document from project folder", zap.Error(err))
			return db.Error(err)
		}
	} else if !db.IsErrNotFound(err) {
		i.logger.Warn("failed to get project folder", zap.Error(err))
		return db.Error(err)
	}
	if err = i.live(ctx, tx[0], workspace, EventLinksChanged, documentEvent(id, levels...)); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// LinkTask links a page to a task of its workspace, whose project must not
// be archived.
func (i *Instance) LinkTask(
	ctx context.Context,
	workspace, id, task types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		if err := i.writableTask(ctx, workspace, task, tx); err != nil {
			return err
		}
		if _, err := q.InsertDocumentTask(ctx, &repository.InsertDocumentTaskParams{
			Document: id, Task: task, CreatedBy: types.NewNullIDV7FromIDV7(actor),
		}); err != nil {
			i.logger.Warn("failed to link document to task", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, workspace, EventLinksChanged, documentEvent(id))
	})
}

// UnlinkTask unlinks a page from a task.
func (i *Instance) UnlinkTask(ctx context.Context, workspace, id, task types.IDV7, tx ...pgx.Tx) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		if err := i.writableTask(ctx, workspace, task, tx); err != nil {
			return err
		}
		if _, err := q.DeleteDocumentTask(
			ctx,
			&repository.DeleteDocumentTaskParams{Document: id, Task: task},
		); err != nil {
			i.logger.Warn("failed to unlink document from task", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, workspace, EventLinksChanged, documentEvent(id))
	})
}

// DocumentLinks are what a page is linked to.
type DocumentLinks struct {
	Folders  []types.IDV7 // Folders are those it is linked into, but its home.
	Projects []types.IDV7
	Tasks    []types.IDV7
}

// Links returns the folders (other than its home), projects and tasks a
// page is linked to.
func (i *Instance) Links(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (DocumentLinks, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	var links DocumentLinks
	var err error
	if links.Folders, err = q.SelectDocumentFolderLinks(ctx, id); err != nil {
		i.logger.Warn("failed to read document folder links", zap.Error(err))
		return DocumentLinks{}, db.Error(err)
	}
	if links.Projects, err = q.SelectDocumentProjects(ctx, id); err != nil {
		i.logger.Warn("failed to read document projects", zap.Error(err))
		return DocumentLinks{}, db.Error(err)
	}
	if links.Tasks, err = q.SelectDocumentTasks(ctx, id); err != nil {
		i.logger.Warn("failed to read document tasks", zap.Error(err))
		return DocumentLinks{}, db.Error(err)
	}
	return links, nil
}

// Owners returns the owners of a page, oldest first.
func (i *Instance) Owners(ctx context.Context, id types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error) {
	owners, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectDocumentOwners(ctx, id)
	if err != nil {
		i.logger.Warn("failed to read document owners", zap.Error(err))
		return nil, db.Error(err)
	}
	return owners, nil
}

// AddOwner makes an active member of the workspace an owner of a page.
func (i *Instance) AddOwner(ctx context.Context, workspace, id, user types.IDV7, tx ...pgx.Tx) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		member, err := i.workspaces.IsMember(ctx, workspace, user, tx)
		if err != nil {
			return err
		}
		if !member {
			return ErrInvalidOwner
		}
		if err = q.InsertDocumentOwner(
			ctx,
			&repository.InsertDocumentOwnerParams{Document: id, User: user},
		); err != nil {
			i.logger.Warn("failed to add document owner", zap.Error(err))
			return db.Error(err)
		}
		return i.live(ctx, tx, workspace, EventOwnersChanged, documentEvent(id))
	})
}

// RemoveOwner removes an owner of a page, who keeps at least one.
func (i *Instance) RemoveOwner(ctx context.Context, workspace, id, user types.IDV7, tx ...pgx.Tx) error {
	return i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, workspace, id); err != nil {
			return err
		}
		owners, err := q.SelectDocumentOwners(ctx, id)
		if err != nil {
			i.logger.Warn("failed to read document owners", zap.Error(err))
			return db.Error(err)
		}
		n, err := q.DeleteDocumentOwner(ctx, &repository.DeleteDocumentOwnerParams{Document: id, User: user})
		if err != nil {
			i.logger.Warn("failed to remove document owner", zap.Error(err))
			return db.Error(err)
		}
		if n == 0 && len(owners) == 1 && owners[0] == user {
			return ErrLastOwner
		}
		if n == 0 {
			return nil
		}
		return i.live(ctx, tx, workspace, EventOwnersChanged, documentEvent(id))
	})
}

// page returns a page of the workspace, trashed or not.
func (i *Instance) page(ctx context.Context, q repository.TXQuerier, workspace, id types.IDV7) (Document, error) {
	row, err := q.SelectDocumentByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Document{}, ErrNoSuchDocument
	}
	if err != nil {
		i.logger.Warn("failed to get document", zap.Error(err))
		return Document{}, db.Error(err)
	}
	d := documentFromDB(row)
	if d.Workspace != workspace || !d.IsPage() {
		return Document{}, ErrNoSuchDocument
	}
	return d, nil
}

// changeablePage returns a page that can change: in the workspace, not
// trashed, and not homed in an archived project's folder.
func (i *Instance) changeablePage(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, id types.IDV7,
) (Document, error) {
	d, err := i.page(ctx, q, workspace, id)
	if err != nil {
		return Document{}, err
	}
	if d.TrashedAt != nil {
		return Document{}, ErrTrashed
	}
	if d.Folder.Valid {
		if _, err = i.writableDepth(ctx, q, workspace, d.Folder); errors.Is(err, projects.ErrProjectArchived) {
			return Document{}, err
		}
	}
	return d, nil
}

// writableProject checks a project is in the workspace and not archived.
func (i *Instance) writableProject(ctx context.Context, workspace, project types.IDV7, tx ...pgx.Tx) error {
	p, err := i.projects.Get(ctx, project, tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return ErrInvalidLink
	}
	if err != nil {
		return err
	}
	if p.Workspace() != workspace {
		return ErrInvalidLink
	}
	if p.ArchivedAt() != nil {
		return projects.ErrProjectArchived
	}
	return nil
}

// writableTask checks a task is in the workspace and its project not
// archived.
func (i *Instance) writableTask(ctx context.Context, workspace, task types.IDV7, tx ...pgx.Tx) error {
	t, err := i.projects.GetTask(ctx, task, tx...)
	if errors.Is(err, projects.ErrNoSuchTask) {
		return ErrInvalidLink
	}
	if err != nil {
		return err
	}
	return i.writableProject(ctx, workspace, t.Project, tx...)
}

// liveProjectLink publishes the link of a page to a project, shown in the
// project's folder.
func (i *Instance) liveProjectLink(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	d Document,
	project types.IDV7,
) error {
	levels := []types.NullIDV7{}
	folder, err := q.SelectProjectFolder(ctx, project)
	switch {
	case err == nil:
		levels = append(levels, types.NewNullIDV7FromIDV7(&folder.ID))
	case !db.IsErrNotFound(err):
		i.logger.Warn("failed to get project folder", zap.Error(err))
		return db.Error(err)
	}
	return i.live(ctx, tx, d.Workspace, EventLinksChanged, documentEvent(d.ID, levels...))
}

// syncProjectFolderLinks links a page into the folder of every project it
// is linked to, but its home.
func (i *Instance) syncProjectFolderLinks(
	ctx context.Context,
	q repository.TXQuerier,
	d Document,
	actor *types.IDV7,
) error {
	linked, err := q.SelectDocumentProjects(ctx, d.ID)
	if err != nil {
		i.logger.Warn("failed to read document projects", zap.Error(err))
		return db.Error(err)
	}
	for _, project := range linked {
		folder, errFolder := q.SelectProjectFolder(ctx, project)
		if db.IsErrNotFound(errFolder) {
			continue
		}
		if errFolder != nil {
			i.logger.Warn("failed to get project folder", zap.Error(errFolder))
			return db.Error(errFolder)
		}
		if d.Folder.Valid && d.Folder.IDV7 == folder.ID {
			continue
		}
		if err = i.insertFolderLink(ctx, q, d, folder.ID, actor); err != nil {
			return err
		}
	}
	if d.Folder.Valid {
		// The page's home holds it already.
		if _, err = q.DeleteFolderLink(
			ctx,
			&repository.DeleteFolderLinkParams{Document: d.ID, Folder: d.Folder.IDV7},
		); err != nil {
			i.logger.Warn("failed to drop the home folder link", zap.Error(err))
			return db.Error(err)
		}
	}
	return nil
}

// insertFolderLink links a page into a folder, last of it.
func (i *Instance) insertFolderLink(
	ctx context.Context,
	q repository.TXQuerier,
	d Document,
	folder types.IDV7,
	actor *types.IDV7,
) error {
	rank, err := i.lastRank(ctx, q, d.Workspace, types.NewNullIDV7FromIDV7(&folder))
	if err != nil {
		return err
	}
	if err = q.InsertFolderLink(ctx, &repository.InsertFolderLinkParams{
		Document: d.ID, Folder: folder, Rank: rank, CreatedBy: types.NewNullIDV7FromIDV7(actor),
	}); err != nil {
		i.logger.Warn("failed to link document into folder", zap.Error(err))
		return db.Error(err)
	}
	return nil
}
