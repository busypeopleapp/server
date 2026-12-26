package documents

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrVersionConflict is returned when a page changed since the version
	// a change was made on: read it again.
	ErrVersionConflict = errors.New("the page changed since that version")
	// ErrLiveEditing is returned when members co-edit a page and their
	// latest steps are not saved in a version yet: try again later.
	ErrLiveEditing = errors.New("the page has live edits not saved yet")
)

// AbandonedStepsAfter is how long co-editing steps wait for a snapshot,
// with no editor left on the page, before they count as abandoned: their
// editor left before saving one (a tab closed mid-edit), and nobody else
// will. A save then drops them instead of waiting forever.
const AbandonedStepsAfter = 2 * time.Minute

// UpdatePageParams carries a change of a page made on one of its
// versions, by [Instance.UpdatePage].
type UpdatePageParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	// Version is the version the change was made on: the latest, else
	// [ErrVersionConflict].
	Version int32
	// Name renames the page; nil keeps its name.
	Name *string
	// Blocks are its new content, as a new version; nil keeps it.
	Blocks *[]NewBlock
	Actor  *types.IDV7
}

// PageVersion reads a page's version, the latest when version is 0, with
// its blocks: [ErrVersionConflict] when version is not the latest. Returns
// the version's number.
func (i *Instance) PageVersion(ctx context.Context, id types.IDV7, version int32) (int32, []Block, error) {
	q := i.db.Read().GetRepository()
	latest, err := q.SelectMaxDocumentVersion(ctx, id)
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return 0, nil, db.Error(err)
	}
	if version != 0 && version != latest {
		return 0, nil, ErrVersionConflict
	}
	blocks, err := i.loadPreviousVersionBlocks(ctx, q, id, latest)
	if err != nil {
		return 0, nil, err
	}
	return latest, blocks, nil
}

// UpdatePage renames a page and saves its new content, in one
// transaction, when it has not changed since the version the change was
// made on ([ErrVersionConflict]) and, for new content, when no co-editing
// steps wait for a snapshot ([ErrLiveEditing]): the new version would drop
// them. Steps abandoned (see [AbandonedStepsAfter]) are dropped instead.
// Co-editors reload it. Threads whose marked text or block the new
// content no longer holds become threads on the whole page, keeping their
// quote. Returns the page and its latest version's number.
func (i *Instance) UpdatePage(ctx context.Context, params UpdatePageParams) (Document, int32, error) {
	var (
		out    Document
		number int32
	)
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		row, err := i.lockPage(ctx, q, params)
		if err != nil {
			return err
		}
		out, number = documentFromDB(row), params.Version
		if params.Blocks != nil {
			v, errSave := i.savePageContent(ctx, q, tx, row, number, *params.Blocks, params.Actor)
			if errSave != nil {
				return errSave
			}
			number = v.Version
		}
		if params.Name != nil {
			out, err = i.Update(ctx, out.ID, UpdateParams{Name: params.Name, Actor: params.Actor}, tx)
			return err
		}
		if row, err = q.SelectDocumentByID(ctx, out.ID); err != nil {
			i.logger.Warn("failed to read a page", zap.Error(err))
			return db.Error(err)
		}
		out = documentFromDB(row)
		return nil
	})
	if err != nil {
		return Document{}, 0, err
	}
	return out, number, nil
}

// lockPage locks a page of the workspace, changeable, whose latest
// version is the one a change was made on.
func (i *Instance) lockPage(
	ctx context.Context,
	q repository.TXQuerier,
	params UpdatePageParams,
) (*repository.Document, error) {
	return i.lockContent(ctx, q, params.Workspace, params.Document, params.Version, Document.IsPage)
}

// lockContent locks a document of the workspace that accept takes,
// changeable, whose latest version is the one a change was made on.
func (i *Instance) lockContent(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, document types.IDV7,
	version int32,
	accept func(Document) bool,
) (*repository.Document, error) {
	row, err := q.SelectDocumentByIDForUpdate(ctx, document)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchDocument
	}
	if err != nil {
		i.logger.Warn("failed to lock a document", zap.Error(err))
		return nil, db.Error(err)
	}
	d := documentFromDB(row)
	if d.Workspace != workspace || !accept(d) {
		return nil, ErrNoSuchDocument
	}
	if err = i.requireChangeable(ctx, q, d); err != nil {
		return nil, err
	}
	latest, err := q.SelectMaxDocumentVersion(ctx, d.ID)
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return nil, db.Error(err)
	}
	if latest != version {
		return nil, ErrVersionConflict
	}
	return row, nil
}

// savePageContent saves a page's or a description's new content as a new
// version, on its latest one (see [Instance.replaceContent]). Returns the
// new version.
func (i *Instance) savePageContent(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	latest int32,
	blocks []NewBlock,
	actor *types.IDV7,
) (Version, error) {
	var out Version
	err := i.replaceContent(ctx, q, tx, doc, latest, func() error {
		var err error
		out, err = i.CreateVersion(ctx, CreateVersionParams{Document: doc.ID, Blocks: blocks, Actor: actor}, tx)
		return err
	})
	return out, err
}

// replaceContent runs save, which replaces the content of a page or a
// description whose latest version is latest, unless co-editing steps wait
// for a snapshot and are not abandoned, and detaches the threads it no
// longer holds.
func (i *Instance) replaceContent(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	latest int32,
	save func() error,
) error {
	collab, err := i.lockCollab(ctx, q, doc.ID)
	if err != nil {
		return err
	}
	if collab.SnapshotVersion.Valid && collab.SnapshotVersion.Int32 == latest &&
		collab.Version > collab.SnapshotSteps {
		if !i.stepsAbandoned(ctx, collab) {
			return ErrLiveEditing
		}
		// The save resets co-editing: the steps go.
		i.logger.Warn("dropping co-editing steps abandoned without a snapshot",
			zap.Stringer("document", doc.ID),
			zap.Int32("steps", collab.Version-collab.SnapshotSteps),
			zap.Time("last_push", collab.UpdatedAt),
		)
	}
	before, err := i.latestMarks(ctx, q, doc.ID)
	if err != nil {
		return err
	}
	if err = save(); err != nil {
		return err
	}
	return i.detachThreads(ctx, q, tx, doc, before)
}

// detachThreads makes the threads of a page whose marked text or block
// the version before held, and its latest no longer holds, threads on the
// whole page.
func (i *Instance) detachThreads(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	before threadMarks,
) error {
	after, err := i.latestMarks(ctx, q, doc.ID)
	if err != nil {
		return err
	}
	rows, err := q.SelectThreads(ctx, doc.ID)
	if err != nil {
		i.logger.Warn("failed to read the threads of a page", zap.Error(err))
		return db.Error(err)
	}
	var lost []types.IDV7
	for _, r := range rows {
		t := threadFromDB(r)
		switch t.Anchor {
		case AnchorText:
			if slices.Contains(before.marked, t.ID) && !slices.Contains(after.marked, t.ID) {
				lost = append(lost, t.ID)
			}
		case AnchorBlock:
			if slices.Contains(before.blocks, t.Block.IDV7) && !slices.Contains(after.blocks, t.Block.IDV7) {
				lost = append(lost, t.ID)
			}
		case AnchorPage:
		}
	}
	if len(lost) == 0 {
		return nil
	}
	if _, err = q.DetachThreads(ctx, &repository.DetachThreadsParams{Document: doc.ID, Ids: lost}); err != nil {
		i.logger.Warn("failed to detach threads", zap.Error(err))
		return db.Error(err)
	}
	return i.live(ctx, tx, doc.Workspace, EventCommentsChanged, documentEvent(doc.ID))
}

// stepsAbandoned tells whether the co-editing steps of a page waiting for
// a snapshot are abandoned: none pushed for AbandonedStepsAfter, and no
// editor left on the page. When the editors cannot be read, they are not.
func (i *Instance) stepsAbandoned(ctx context.Context, collab *repository.DocumentsCollab) bool {
	if time.Since(collab.UpdatedAt) < AbandonedStepsAfter {
		return false
	}
	editors, err := i.Editors(ctx, collab.Document)
	if err != nil {
		i.logger.Warn("failed to read a page's editors", zap.Error(err))
		return false
	}
	return len(editors) == 0
}
