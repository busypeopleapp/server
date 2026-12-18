package documents

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// ErrForbidden is returned when the viewer sees a folder or a document but
// its level does not allow the action. Below [LevelView] the item is
// hidden, and reported missing instead ([ErrNoSuchFolder],
// [ErrNoSuchDocument]).
var ErrForbidden = errors.New("access level does not allow this")

// RequireLevel checks a level is at least `minLevel`: below [LevelView]
// the item is hidden (`hidden`, such as [ErrNoSuchDocument]); otherwise the
// action is [ErrForbidden].
func RequireLevel(level, minLevel Level, hidden error) error {
	switch {
	case level >= minLevel:
		return nil
	case level < LevelView:
		return hidden
	default:
		return ErrForbidden
	}
}

// RequireInWorkspace checks a document belongs to the workspace, and is a
// page or the description of a project ([ErrNoSuchDocument]).
func RequireInWorkspace(d Document, workspace types.IDV7) error {
	if d.Workspace != workspace || (!d.IsPage() && !d.Project.Valid) {
		return ErrNoSuchDocument
	}
	return nil
}

// NeedsOpenProject reports whether acting on a document at `minLevel`
// needs its project not archived: a description is changed (past
// commenting) only while its project is not archived.
func NeedsOpenProject(d Document, minLevel Level) bool {
	return !d.IsPage() && minLevel > LevelComment
}

// AccessDocument returns a document of the workspace on which the viewer has at
// least `minLevel`, with that level.
//
// A page needs the documents base ([ErrDisabled]). A description follows
// its project: changed by its members and the workspace admins while the
// project is not archived ([projects.ErrProjectArchived]), viewed by every
// member unless the project is private. A document the viewer does not
// see is [ErrNoSuchDocument]; a level too low for the action is
// [ErrForbidden].
func (i *Instance) AccessDocument(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
	id types.IDV7,
	minLevel Level,
) (Document, Level, error) {
	return i.accessDocument(ctx, workspace, viewer, id, minLevel)
}

// AccessDocumentInTx is [Instance.AccessDocument] read in a transaction,
// on the primary: it sees a document a change just made, which the
// replica may not have yet.
func (i *Instance) AccessDocumentInTx(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	viewer Viewer,
	id types.IDV7,
	minLevel Level,
) (Document, Level, error) {
	return i.accessDocument(ctx, workspace, viewer, id, minLevel, tx)
}

// AccessFolder returns the viewer's level on a folder of the workspace
// (null: the root, which everyone adds to, at [LevelEdit]) when it is at
// least `minLevel`. Folders need the documents base ([ErrDisabled]). A
// folder the viewer does not see is [ErrNoSuchFolder]; a level too low for
// the action is [ErrForbidden].
func (i *Instance) AccessFolder(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
	folder types.NullIDV7,
	minLevel Level,
) (Level, error) {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return LevelNone, err
	}
	if !folder.Valid {
		return LevelEdit, RequireLevel(LevelEdit, minLevel, ErrNoSuchFolder)
	}
	levels, err := i.FolderLevels(ctx, workspace, viewer, []types.IDV7{folder.IDV7})
	if err != nil {
		return LevelNone, err
	}
	level := levels[folder.IDV7]
	return level, RequireLevel(level, minLevel, ErrNoSuchFolder)
}

// requireOpenProject checks a description's project is not archived; a
// missing project hides the description ([ErrNoSuchDocument]).
func (i *Instance) requireOpenProject(ctx context.Context, project types.IDV7, tx ...pgx.Tx) error {
	p, err := i.projects.Get(ctx, project, tx...)
	if errors.Is(err, projects.ErrNoSuchProject) {
		return ErrNoSuchDocument
	}
	if err != nil {
		return err
	}
	return projects.RequireNotArchived(p)
}

// accessDocument is AccessDocument, read in tx when given.
func (i *Instance) accessDocument(
	ctx context.Context,
	workspace types.IDV7,
	viewer Viewer,
	id types.IDV7,
	minLevel Level,
	tx ...pgx.Tx,
) (Document, Level, error) {
	d, err := i.Get(ctx, id, tx...)
	if err != nil {
		return Document{}, LevelNone, err
	}
	if err = RequireInWorkspace(d, workspace); err != nil {
		return Document{}, LevelNone, err
	}
	if d.IsPage() {
		if err = i.RequireEnabled(ctx, workspace); err != nil {
			return Document{}, LevelNone, err
		}
	}
	a := i.newAccess(workspace, viewer)
	a.tx = tx
	levels, err := a.documentLevels(ctx, []Document{d})
	if err != nil {
		return Document{}, LevelNone, err
	}
	level := levels[d.ID]
	if err = RequireLevel(level, minLevel, ErrNoSuchDocument); err != nil {
		return Document{}, LevelNone, err
	}
	if NeedsOpenProject(d, minLevel) {
		if err = i.requireOpenProject(ctx, d.Project.IDV7, tx...); err != nil {
			return Document{}, LevelNone, err
		}
	}
	return d, level, nil
}
