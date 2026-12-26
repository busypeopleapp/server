package documents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/ranks"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// MaxFolderDepth is how deep folders nest: a folder at the root is at
// depth 1.
const MaxFolderDepth = 10

var (
	// ErrNoSuchFolder is returned for a folder that is not in the workspace.
	ErrNoSuchFolder = errors.New("no such folder")
	// ErrSystemFolder is returned when renaming, moving or trashing a
	// system folder (see [FolderSystem]), or creating something directly in
	// `/projects` or `/integrations`.
	ErrSystemFolder = errors.New("system folders cannot be changed")
	// ErrUsedFolderName is returned when a sibling folder has the name,
	// whatever its case.
	ErrUsedFolderName = errors.New("a folder of this name already exists here")
	// ErrTooDeep is returned when a folder would be deeper than
	// [MaxFolderDepth].
	ErrTooDeep = errors.New("folders are nested too deep")
	// ErrInvalidMove is returned when moving a folder into itself or one
	// of its subfolders.
	ErrInvalidMove = errors.New("a folder cannot move into itself")
	// ErrInvalidPosition is returned when the siblings to place an item
	// before or after are not in its new folder.
	ErrInvalidPosition = errors.New("invalid position among siblings")
)

// FolderSystem tells the system folders apart.
type FolderSystem string

const (
	// FolderProjects is the `/projects` folder of a workspace.
	FolderProjects FolderSystem = "projects"
	// FolderProject is the folder of a project, in `/projects`.
	FolderProject FolderSystem = "project"
	// FolderIntegrations is the `/integrations` folder of a workspace.
	FolderIntegrations FolderSystem = "integrations"
	// FolderIntegration is the folder of an integration, in
	// `/integrations`.
	FolderIntegration FolderSystem = "integration"
)

// Folder is a folder of the documents tree.
type Folder struct {
	ID         types.IDV7
	Workspace  types.IDV7
	Parent     types.NullIDV7 // Parent is null for a folder at the root.
	Name       string
	Rank       string
	Restricted bool
	// System is empty for a user folder.
	System FolderSystem
	// Project is the project of a project folder.
	Project types.NullIDV7
	// Integration is the integration of an integration's folder.
	Integration types.NullIDV7
	// ProjectArchived tells the folder's project is archived: the folder
	// and the documents homed in it are read-only.
	ProjectArchived bool
	// HasChildren is set by [Instance.Children] only.
	HasChildren bool
	CreatedBy   types.NullIDV7
	CreatedAt   time.Time
	UpdatedAt   time.Time
	TrashedAt   *time.Time
}

// TreeDocument is a page in a folder: homed in it, or linked into it.
type TreeDocument struct {
	Document

	// Position is the page's rank in this folder: its own for its home,
	// the link's for a linked page.
	Position string
	IsLink   bool
}

// Position places an item among the children of its folder: right after
// `After` and right before `Before`, either of which may be nil. Both nil
// put it last.
type Position struct {
	After  *types.IDV7
	Before *types.IDV7
}

// CreateFolder creates a folder, last of its parent (null: the root).
func (i *Instance) CreateFolder(
	ctx context.Context,
	workspace types.IDV7,
	parent types.NullIDV7,
	name string,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Folder, error) {
	name, err := validName(name)
	if err != nil {
		return Folder{}, err
	}
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Folder{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	depth, err := i.writableDepth(ctx, q, workspace, parent)
	if err != nil {
		return Folder{}, err
	}
	if depth+1 > MaxFolderDepth {
		return Folder{}, ErrTooDeep
	}
	rank, err := i.lastRank(ctx, q, workspace, parent)
	if err != nil {
		return Folder{}, err
	}
	row, err := q.InsertFolder(ctx, &repository.InsertFolderParams{
		Workspace: workspace,
		Parent:    parent,
		Name:      name,
		Rank:      rank,
		CreatedBy: types.NewNullIDV7FromIDV7(actor),
	})
	if db.IsUniqueViolation(err) {
		return Folder{}, ErrUsedFolderName
	}
	if err != nil {
		i.logger.Warn("failed to create folder", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	if err = i.insertFolderEntries(ctx, q, row, actor); err != nil {
		return Folder{}, err
	}
	if err = i.live(ctx, tx[0], workspace, EventFolderCreated, folderEvent(row.ID, parent)); err != nil {
		return Folder{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Folder{}, err
	}
	FoldersCreatedTotal.Inc()
	return folderFromDB(row, false), nil
}

// GetFolder returns a folder of a workspace.
func (i *Instance) GetFolder(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (Folder, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectFolder(ctx, &repository.SelectFolderParams{ID: id, Workspace: workspace})
	if db.IsErrNotFound(err) {
		return Folder{}, ErrNoSuchFolder
	}
	if err != nil {
		i.logger.Warn("failed to get folder", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	return folderFromDB(&row.DocumentsFolder, row.ProjectArchivedAt.Valid), nil
}

// RenameFolder renames a user folder.
func (i *Instance) RenameFolder(
	ctx context.Context,
	workspace, id types.IDV7,
	name string,
	tx ...pgx.Tx,
) (Folder, error) {
	name, err := validName(name)
	if err != nil {
		return Folder{}, err
	}
	var out Folder
	err = i.write(ctx, tx, func(q repository.TXQuerier, tx pgx.Tx) error {
		f, errFolder := i.changeableFolder(ctx, q, workspace, id)
		if errFolder != nil {
			return errFolder
		}
		row, errRename := q.RenameFolder(ctx, &repository.RenameFolderParams{ID: id, Workspace: workspace, Name: name})
		if db.IsUniqueViolation(errRename) {
			return ErrUsedFolderName
		}
		if errRename != nil {
			i.logger.Warn("failed to rename folder", zap.Error(errRename))
			return db.Error(errRename)
		}
		out = folderFromDB(row, false)
		return i.live(ctx, tx, workspace, EventFolderRenamed, folderEvent(id, f.Parent))
	})
	if err != nil {
		return Folder{}, err
	}
	return out, nil
}

// MoveFolder moves a user folder into another (null: the root), at a
// position among its new siblings.
func (i *Instance) MoveFolder(
	ctx context.Context,
	workspace, id types.IDV7,
	parent types.NullIDV7,
	position Position,
	tx ...pgx.Tx,
) (Folder, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Folder{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	current, err := i.changeableFolder(ctx, q, workspace, id)
	if err != nil {
		return Folder{}, err
	}
	depth, err := i.writableDepth(ctx, q, workspace, parent)
	if err != nil {
		return Folder{}, err
	}
	if parent.Valid {
		ancestors, errAnc := q.SelectFolderAncestors(ctx, parent.IDV7)
		if errAnc != nil {
			i.logger.Warn("failed to read folder ancestors", zap.Error(errAnc))
			return Folder{}, db.Error(errAnc)
		}
		if slices.ContainsFunc(ancestors, func(a *repository.SelectFolderAncestorsRow) bool { return a.ID == id }) {
			return Folder{}, ErrInvalidMove
		}
	}
	height, err := q.SelectFolderSubtreeHeight(ctx, id)
	if err != nil {
		i.logger.Warn("failed to measure folder subtree", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	if depth+int(height) > MaxFolderDepth {
		return Folder{}, ErrTooDeep
	}
	rank, err := i.rankAt(ctx, q, workspace, parent, id, position)
	if err != nil {
		return Folder{}, err
	}
	row, err := q.MoveFolder(
		ctx,
		&repository.MoveFolderParams{ID: id, Workspace: workspace, Parent: parent, Rank: rank},
	)
	if db.IsUniqueViolation(err) {
		return Folder{}, ErrUsedFolderName
	}
	if err != nil {
		i.logger.Warn("failed to move folder", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	if err = i.live(ctx, tx[0], workspace, EventFolderMoved, folderEvent(id, current.Parent, parent)); err != nil {
		return Folder{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Folder{}, err
	}
	return folderFromDB(row, false), nil
}

// TrashFolder moves a user folder, its subfolders and the pages homed in
// them to the trash. Pages only linked into them stay where they are.
func (i *Instance) TrashFolder(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	f, err := i.changeableFolder(ctx, q, workspace, id)
	if err != nil {
		return err
	}
	if _, err = q.SetFolderTreeTrashed(ctx, &repository.SetFolderTreeTrashedParams{
		ID: id, Trashed: true, By: types.NewNullIDV7FromIDV7(actor),
	}); err != nil {
		i.logger.Warn("failed to trash folder", zap.Error(err))
		return db.Error(err)
	}
	if err = i.live(ctx, tx[0], workspace, EventFolderTrashed, folderEvent(id, f.Parent)); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// RestoreFolder brings a trashed folder back with what was trashed with
// it, into its parent, or at the root when the parent is trashed too.
func (i *Instance) RestoreFolder(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (Folder, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Folder{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	row, err := q.SelectFolder(ctx, &repository.SelectFolderParams{ID: id, Workspace: workspace})
	if db.IsErrNotFound(err) {
		return Folder{}, ErrNoSuchFolder
	}
	if err != nil {
		i.logger.Warn("failed to get folder", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	f := row.DocumentsFolder
	if !f.TrashedAt.Valid {
		return folderFromDB(&f, false), nil
	}
	if f.Parent.Valid {
		if _, errParent := i.writableDepth(ctx, q, workspace, f.Parent); errParent != nil {
			if err = i.moveToRoot(ctx, q, &f); err != nil {
				return Folder{}, err
			}
		}
	}
	if _, err = q.SetFolderTreeTrashed(ctx, &repository.SetFolderTreeTrashedParams{
		ID: id, Trashed: false, TrashedAt: f.TrashedAt,
	}); db.IsUniqueViolation(err) {
		return Folder{}, ErrUsedFolderName
	} else if err != nil {
		i.logger.Warn("failed to restore folder", zap.Error(err))
		return Folder{}, db.Error(err)
	}
	if err = i.live(ctx, tx[0], workspace, EventFolderRestored, folderEvent(id, f.Parent)); err != nil {
		return Folder{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Folder{}, err
	}
	return i.GetFolder(ctx, workspace, id)
}

// Path returns a folder and its ancestors, from the root down to it.
func (i *Instance) Path(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) ([]Folder, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectFolderAncestors(ctx, id)
	if err != nil {
		i.logger.Warn("failed to read folder ancestors", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 || rows[0].Workspace != workspace {
		return nil, ErrNoSuchFolder
	}
	out := make([]Folder, 0, len(rows))
	for _, r := range slices.Backward(rows) {
		out = append(out, Folder{
			ID: r.ID, Workspace: r.Workspace, Parent: r.Parent, Name: r.Name, Restricted: r.Restricted,
			System: FolderSystem(r.System.DocumentsFolderSystem), Project: r.Project, Integration: r.Integration,
			ProjectArchived: r.ProjectArchivedAt.Valid, TrashedAt: db.ToTimePTR(r.TrashedAt),
		})
	}
	return out, nil
}

// Children returns the folders and pages of a folder (null: the root), not
// trashed, each in rank order.
func (i *Instance) Children(
	ctx context.Context,
	workspace types.IDV7,
	folder types.NullIDV7,
	tx ...pgx.Tx,
) ([]Folder, []TreeDocument, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	if folder.Valid {
		if _, err := i.GetFolder(ctx, workspace, folder.IDV7, tx...); err != nil {
			return nil, nil, err
		}
	}
	folderRows, err := q.SelectChildFolders(
		ctx,
		&repository.SelectChildFoldersParams{Workspace: workspace, Parent: folder},
	)
	if err != nil {
		i.logger.Warn("failed to list child folders", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	docRows, err := q.SelectChildDocuments(ctx, &repository.SelectChildDocumentsParams{
		Workspace: workspace,
		Folder:    folder,
	})
	if err != nil {
		i.logger.Warn("failed to list child documents", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	folders := slicesteroid.Map(folderRows, func(r *repository.SelectChildFoldersRow) Folder {
		f := folderFromDB(&r.DocumentsFolder, r.ProjectArchivedAt.Valid)
		f.HasChildren = r.HasChildren
		return f
	})
	docs := slicesteroid.Map(docRows, func(r *repository.SelectChildDocumentsRow) TreeDocument {
		return TreeDocument{Document: documentFromDB(&r.Document), Position: r.Position, IsLink: r.IsLink}
	})
	return folders, docs, nil
}

// insertFolderEntries gives a new folder its default access: its creator
// manages it and, at the root, the workspace members view it.
func (i *Instance) insertFolderEntries(
	ctx context.Context,
	q repository.TXQuerier,
	f *repository.DocumentsFolder,
	actor *types.IDV7,
) error {
	target := types.NewNullIDV7FromIDV7(&f.ID)
	if !f.Parent.Valid {
		if err := i.insertRootEntries(ctx, q, f.Workspace, types.NullIDV7{}, target, actor); err != nil {
			return err
		}
	}
	if actor == nil {
		return nil
	}
	return i.insertEntry(ctx, q, f.Workspace, types.NullIDV7{}, target, NewEntry{
		Principal: PrincipalUser,
		ID:        types.NewNullIDV7FromIDV7(actor),
		Level:     LevelManage,
	}, SourceDirect, actor)
}

// writableDepth checks things can be created in or moved into a folder
// (null: the root): it exists in the workspace, is not trashed, is not
// `/projects` nor `/integrations`, and no project above it is archived. Returns its depth.
func (i *Instance) writableDepth(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	folder types.NullIDV7,
) (int, error) {
	if !folder.Valid {
		return 0, nil
	}
	rows, err := q.SelectFolderAncestors(ctx, folder.IDV7)
	if err != nil {
		i.logger.Warn("failed to read folder ancestors", zap.Error(err))
		return 0, db.Error(err)
	}
	if len(rows) == 0 || rows[0].Workspace != workspace {
		return 0, ErrNoSuchFolder
	}
	if rows[0].TrashedAt.Valid {
		return 0, ErrTrashed
	}
	if FolderSystem(rows[0].System.DocumentsFolderSystem).holdsSystem() {
		return 0, ErrSystemFolder
	}
	if slices.ContainsFunc(
		rows,
		func(r *repository.SelectFolderAncestorsRow) bool { return r.ProjectArchivedAt.Valid },
	) {
		return 0, projects.ErrProjectArchived
	}
	return len(rows), nil
}

// holdsSystem tells whether the folder only holds system folders:
// `/projects` and `/integrations`.
func (s FolderSystem) holdsSystem() bool {
	return s == FolderProjects || s == FolderIntegrations
}

// writableFolder is [Instance.writableDepth] returning the folder itself
// (nil for the root).
func (i *Instance) writableFolder(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	folder types.NullIDV7,
) (*Folder, error) {
	if _, err := i.writableDepth(ctx, q, workspace, folder); err != nil {
		return nil, err
	}
	if !folder.Valid {
		return nil, nil
	}
	row, err := q.SelectFolder(ctx, &repository.SelectFolderParams{ID: folder.IDV7, Workspace: workspace})
	if err != nil {
		i.logger.Warn("failed to get folder", zap.Error(err))
		return nil, db.Error(err)
	}
	f := folderFromDB(&row.DocumentsFolder, row.ProjectArchivedAt.Valid)
	return &f, nil
}

// changeableFolder checks a folder can be renamed, moved or trashed: a
// user folder of the workspace, not trashed, not in an archived project.
func (i *Instance) changeableFolder(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, id types.IDV7,
) (*repository.DocumentsFolder, error) {
	row, err := q.SelectFolder(ctx, &repository.SelectFolderParams{ID: id, Workspace: workspace})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchFolder
	}
	if err != nil {
		i.logger.Warn("failed to get folder", zap.Error(err))
		return nil, db.Error(err)
	}
	if row.DocumentsFolder.System.Valid {
		return nil, ErrSystemFolder
	}
	if _, err = i.writableDepth(ctx, q, workspace, types.NewNullIDV7FromIDV7(&id)); err != nil {
		return nil, err
	}
	return &row.DocumentsFolder, nil
}

// moveToRoot moves a folder to the end of the root, for a restore whose
// parent is gone.
func (i *Instance) moveToRoot(ctx context.Context, q repository.TXQuerier, f *repository.DocumentsFolder) error {
	rank, err := i.lastRank(ctx, q, f.Workspace, types.NullIDV7{})
	if err != nil {
		return err
	}
	if _, err = q.MoveFolder(ctx, &repository.MoveFolderParams{
		ID: f.ID, Workspace: f.Workspace, Rank: rank,
	}); db.IsUniqueViolation(err) {
		return ErrUsedFolderName
	} else if err != nil {
		i.logger.Warn("failed to move folder to the root", zap.Error(err))
		return db.Error(err)
	}
	f.Parent = types.NullIDV7{}
	return nil
}

// lastRank is a rank after every child of a folder (null: the root).
func (i *Instance) lastRank(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	folder types.NullIDV7,
) (string, error) {
	return i.rankAt(ctx, q, workspace, folder, types.IDV7{}, Position{})
}

// rankAt computes the rank placing `item` among the children of a folder
// (null: the root), `item` itself left out.
func (i *Instance) rankAt(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	folder types.NullIDV7,
	item types.IDV7,
	position Position,
) (string, error) {
	rows, err := q.SelectSiblings(ctx, &repository.SelectSiblingsParams{Workspace: workspace, Folder: folder})
	if err != nil {
		i.logger.Warn("failed to list siblings", zap.Error(err))
		return "", db.Error(err)
	}
	siblings := slices.DeleteFunc(rows, func(r *repository.SelectSiblingsRow) bool { return r.ID == item })
	indexOf := func(id *types.IDV7) int {
		if id == nil {
			return -1
		}
		return slices.IndexFunc(siblings, func(r *repository.SelectSiblingsRow) bool { return r.ID == *id })
	}
	before, after := "", ""
	switch {
	case position.After != nil:
		idx := indexOf(position.After)
		if idx < 0 {
			return "", ErrInvalidPosition
		}
		before = siblings[idx].Rank
		if idx+1 < len(siblings) {
			after = siblings[idx+1].Rank
		}
		if position.Before != nil && (idx+1 >= len(siblings) || siblings[idx+1].ID != *position.Before) {
			return "", ErrInvalidPosition
		}
	case position.Before != nil:
		idx := indexOf(position.Before)
		if idx < 0 {
			return "", ErrInvalidPosition
		}
		after = siblings[idx].Rank
		if idx > 0 {
			before = siblings[idx-1].Rank
		}
	case len(siblings) > 0:
		before = siblings[len(siblings)-1].Rank
	}
	rank, err := ranks.Between(before, after)
	if err != nil {
		return "", fmt.Errorf("failed to rank among siblings: %w", err)
	}
	return rank, nil
}

func folderFromDB(r *repository.DocumentsFolder, projectArchived bool) Folder {
	return Folder{
		ID:              r.ID,
		Workspace:       r.Workspace,
		Parent:          r.Parent,
		Name:            r.Name,
		Rank:            r.Rank,
		Restricted:      r.Restricted,
		System:          FolderSystem(r.System.DocumentsFolderSystem),
		Project:         r.Project,
		Integration:     r.Integration,
		ProjectArchived: projectArchived,
		CreatedBy:       r.CreatedBy,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
		TrashedAt:       db.ToTimePTR(r.TrashedAt),
	}
}
