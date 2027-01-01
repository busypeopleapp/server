package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// LiveWritingExpiry is how long a page stays written live after a live
	// save: a writer that has nothing new to write saves the same content
	// again before.
	LiveWritingExpiry = time.Minute

	// liveWritingJob names the lock of the job that ends the live writings
	// expired.
	liveWritingJob = "documents.live_writing"
	// liveWritingPeriod is how often it runs.
	liveWritingPeriod = 10 * time.Second
	// liveWritingBatch is how many it ends at most at once.
	liveWritingBatch = 100
)

// LiveWriting tells that a page is being written live: its latest version
// changes at each save of its writer.
type LiveWriting struct {
	Document types.IDV7
	// Version is the number of the version being written.
	Version   int32
	Writer    types.IDV7
	StartedAt time.Time
	// ExpiresAt is when the writing ends without another live save.
	ExpiresAt time.Time
}

// SaveLiveParams carries a live save, by [Instance.SaveLive].
type SaveLiveParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	// Version is the version the content was written on, which the last
	// live save returned: the latest, else [ErrVersionConflict]. A page just
	// created has version 1.
	Version int32
	// Blocks are the content, or Markdown when it is set.
	Blocks   []NewBlock
	Markdown string
	Writer   types.IDV7
}

// SaveLive saves the content of a page its writer updates every few
// seconds. The first save creates a version, as any save does; the next
// ones replace the content of that version, as long as it is the latest,
// without adding any. A block only that version holds keeps its id when it
// changes. Co-editing starts again from the new content.
//
// The page is marked as written live for [LiveWritingExpiry] after each
// save. A version saved otherwise ends the writing, and so does
// [Instance.EndExpiredLiveWritings].
//
// Refused like [Instance.UpdatePage]: [ErrVersionConflict] when someone
// saved a version since, [ErrLiveEditing] while co-editing steps wait for a
// snapshot, or while another writer writes the page live.
func (i *Instance) SaveLive(ctx context.Context, params SaveLiveParams) (Version, LiveWriting, error) {
	blocks := params.Blocks
	if params.Markdown != "" {
		var err error
		if _, blocks, err = i.markdownOn(
			ctx,
			params.Workspace,
			params.Document,
			params.Version,
			params.Markdown,
		); err != nil {
			return Version{}, LiveWriting{}, err
		}
	}
	if err := validateNewBlocks(blocks); err != nil {
		return Version{}, LiveWriting{}, err
	}
	var (
		out  Version
		mark LiveWriting
	)
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		doc, err := i.lockContent(ctx, q, params.Workspace, params.Document, params.Version, Document.IsPage)
		if err != nil {
			return err
		}
		current, err := i.liveWritingOf(ctx, q, doc.ID, params)
		if err != nil {
			return err
		}
		if current != nil {
			out, err = i.replaceLiveVersion(ctx, q, tx, doc, *current, blocks)
		} else {
			out, err = i.savePageContent(ctx, q, tx, doc, params.Version, blocks, &params.Writer)
		}
		if err != nil {
			return err
		}
		row, err := q.UpsertLiveWriting(ctx, &repository.UpsertLiveWritingParams{
			Document: doc.ID, Version: out.Version, Writer: params.Writer, ExpiresAt: time.Now().Add(LiveWritingExpiry),
		})
		if err != nil {
			i.logger.Warn("failed to mark a page as written live", zap.Error(err))
			return db.Error(err)
		}
		mark = liveWritingFromDB(row)
		if current != nil {
			// Replacing the content told it, if it changed.
			return nil
		}
		return i.live(ctx, tx, doc.Workspace, EventLiveSaved, documentEvent(doc.ID))
	})
	if err != nil {
		return Version{}, LiveWriting{}, err
	}
	return out, mark, nil
}

// LiveWriting returns the live writing of a page; nil when nobody writes
// it live.
func (i *Instance) LiveWriting(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*LiveWriting, error) {
	return i.liveWriting(ctx, repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...), id)
}

// EndExpiredLiveWritings ends the live writings nobody saved in time: the
// writer is gone. The version it leaves is announced like a version saved
// then, but in the trash. One server runs it at a time. Returns how many
// ended.
func (i *Instance) EndExpiredLiveWritings(ctx context.Context, now time.Time) (int, error) {
	ended := 0
	_, err := db.RunExclusive(ctx, i.db, liveWritingJob, func(ctx context.Context, tx pgx.Tx) error {
		q := i.db.Write().GetRepository().WithTx(tx)
		documents, err := q.SelectExpiredLiveWritings(ctx, &repository.SelectExpiredLiveWritingsParams{
			Until: now, Limit: liveWritingBatch,
		})
		if err != nil {
			i.logger.Warn("failed to list the live writings expired", zap.Error(err))
			return db.Error(err)
		}
		for _, id := range documents {
			done, errEnd := i.endExpiredLiveWriting(ctx, q, tx, id, now)
			if errEnd != nil {
				return errEnd
			}
			if done {
				ended++
			}
		}
		return nil
	})
	return ended, err
}

// endExpiredLiveWriting ends the live writing of a page, unless a save
// pushed its expiry back meanwhile.
func (i *Instance) endExpiredLiveWriting(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	id types.IDV7,
	now time.Time,
) (bool, error) {
	// Saves lock the page first too.
	doc, err := q.SelectDocumentByIDForUpdate(ctx, id)
	if db.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		i.logger.Warn("failed to lock a page written live", zap.Error(err))
		return false, db.Error(err)
	}
	mark, err := q.DeleteExpiredLiveWriting(ctx, &repository.DeleteExpiredLiveWritingParams{Document: id, Until: now})
	if db.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		i.logger.Warn("failed to end a live writing", zap.Error(err))
		return false, db.Error(err)
	}
	if err = i.live(ctx, tx, doc.Workspace, EventLiveEnded, documentEvent(id)); err != nil {
		return false, err
	}
	if doc.TrashedAt.Valid {
		return true, nil
	}
	row, err := q.SelectDocumentVersionByNumber(ctx, &repository.SelectDocumentVersionByNumberParams{
		Document: id, Version: mark.Version,
	})
	if err != nil {
		i.logger.Warn("failed to read a version written live", zap.Error(err))
		return false, db.Error(err)
	}
	return true, i.announceVersion(ctx, tx, doc, versionFromDB(row), &mark.Writer)
}

// endLiveWriting ends the live writing of a page, if any: another version
// was saved.
func (i *Instance) endLiveWriting(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
) error {
	if doc.Profile != repository.DocumentProfilePage {
		return nil
	}
	n, err := q.DeleteLiveWriting(ctx, doc.ID)
	if err != nil {
		i.logger.Warn("failed to end a live writing", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return nil
	}
	return i.live(ctx, tx, doc.Workspace, EventLiveEnded, documentEvent(doc.ID))
}

func (i *Instance) liveWriting(
	ctx context.Context,
	q repository.Querier,
	id types.IDV7,
) (*LiveWriting, error) {
	row, err := q.SelectLiveWriting(ctx, id)
	if db.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		i.logger.Warn("failed to read a live writing", zap.Error(err))
		return nil, db.Error(err)
	}
	return new(liveWritingFromDB(row)), nil
}

// liveWritingOf returns the live writing of a page a live save goes on
// with; nil when it starts one. [ErrLiveEditing] while another writer
// writes the page.
func (i *Instance) liveWritingOf(
	ctx context.Context,
	q repository.TXQuerier,
	page types.IDV7,
	params SaveLiveParams,
) (*LiveWriting, error) {
	current, err := i.liveWriting(ctx, q, page)
	switch {
	case err != nil:
		return nil, err
	case current == nil:
		return nil, nil
	case current.Writer == params.Writer && current.Version == params.Version:
		return current, nil
	case current.Writer != params.Writer && current.ExpiresAt.After(time.Now()):
		return nil, ErrLiveEditing
	}
	return nil, nil
}

// replaceLiveVersion replaces the content of the version a page is written
// live in. The same content changes nothing, and tells nobody.
func (i *Instance) replaceLiveVersion(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	mark LiveWriting,
	incoming []NewBlock,
) (Version, error) {
	row, err := q.SelectDocumentVersionByNumber(ctx, &repository.SelectDocumentVersionByNumberParams{
		Document: doc.ID, Version: mark.Version,
	})
	if err != nil {
		i.logger.Warn("failed to read a version written live", zap.Error(err))
		return Version{}, db.Error(err)
	}
	base, err := i.loadPreviousVersionBlocks(ctx, q, doc.ID, mark.Version-1)
	if err != nil {
		return Version{}, err
	}
	current, err := i.loadPreviousVersionBlocks(ctx, q, doc.ID, mark.Version)
	if err != nil {
		return Version{}, err
	}
	blocks, err := i.prepareBlocks(ctx, q, tx, doc, CreateVersionParams{
		Document: doc.ID, Blocks: incoming, Actor: &mark.Writer,
	}, current)
	if err != nil {
		return Version{}, err
	}
	if blocks, err = i.followReplacedBlocks(ctx, q, blocks, current); err != nil {
		return Version{}, err
	}
	if blocks, err = i.freeTakenBlockIDs(ctx, q, blocks, current); err != nil {
		return Version{}, err
	}
	resolved, reused, _, err := resolveBlocksAndDiff(blocks, current)
	if err != nil {
		return Version{}, err
	}
	if sameBlocks(reused, current) {
		return versionFromDB(row), nil
	}
	var out Version
	err = i.replaceContent(ctx, q, tx, doc, mark.Version, func() error {
		if errKeep := i.keepLiveBlocks(ctx, q, blocks, resolved, reused, base, current); errKeep != nil {
			return errKeep
		}
		rowIDs, errSave := i.insertResolvedBlocks(ctx, q, resolved, reused, &mark.Writer)
		if errSave != nil {
			return errSave
		}
		moves := blockMoves(blocks, resolved, current)
		diff, errSave := i.liveDiff(ctx, q, base, resolved, rowIDs, moves)
		if errSave != nil {
			return errSave
		}
		if out, errSave = i.rewriteVersion(ctx, q, row.ID, diff, rowIDs); errSave != nil {
			return errSave
		}
		if errSave = i.afterVersion(ctx, q, tx, doc, mentionVersion{
			number:   mark.Version,
			blocks:   resolved,
			rowIDs:   rowIDs,
			previous: current,
			actor:    &mark.Writer,
			moves:    moves,
		}); errSave != nil {
			return errSave
		}
		if errSave = i.dropApprovals(ctx, q, tx, doc, mark.Version); errSave != nil {
			return errSave
		}
		return i.live(ctx, tx, doc.Workspace, EventLiveSaved, documentEvent(doc.ID))
	})
	return out, err
}

// keepLiveBlocks writes in place the blocks changed that only the version
// written live holds, instead of replacing them: they keep their id,
// however often they change. It updates resolved and reused accordingly.
func (i *Instance) keepLiveBlocks(
	ctx context.Context,
	q repository.TXQuerier,
	blocks, resolved []NewBlock,
	reused []*types.IDV7,
	base, current []Block,
) error {
	live := make(map[types.IDV7]bool, len(current))
	for _, b := range current {
		live[b.ID] = true
	}
	for _, b := range base {
		delete(live, b.ID)
	}
	for idx, b := range blocks {
		if reused[idx] != nil || !b.ID.Valid || !live[b.ID.IDV7] {
			continue
		}
		id := b.ID.IDV7
		content, err := injectBlockID(b.Content, id)
		if err != nil {
			return err
		}
		params := &repository.ReplaceDocumentBlockParams{
			ID: id, BlockType: b.BlockType, Content: content, File: b.file,
		}
		if md := BlockMarkdown(content); md != "" {
			params.TextContent = db.FromString(md)
		}
		if err = q.ReplaceDocumentBlock(ctx, params); err != nil {
			i.logger.Warn("failed to replace a block written live", zap.Error(err))
			return db.Error(err)
		}
		if len(b.files) > 0 {
			if err = q.InsertDocumentBlockFiles(ctx, &repository.InsertDocumentBlockFilesParams{
				Block: id, Files: b.files,
			}); err != nil {
				i.logger.Warn("failed to record the files of a block written live", zap.Error(err))
				return db.Error(err)
			}
		}
		resolved[idx].ID, resolved[idx].Content, reused[idx] = b.ID, content, &id
	}
	return nil
}

// liveDiff is the diff of a version written live with the one before it,
// whose blocks are base.
func (i *Instance) liveDiff(
	ctx context.Context,
	q repository.TXQuerier,
	base []Block,
	resolved []NewBlock,
	rowIDs []types.IDV7,
	moves map[string]string,
) (json.RawMessage, error) {
	texts := make(map[string]string, len(base))
	for _, b := range base {
		texts[b.ID.String()] = BlockMarkdown(b.Content)
	}
	replaced, err := i.replacedInLive(ctx, q, texts, rowIDs, moves)
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	diff := make(map[string]blockDiff, len(resolved))
	for idx, b := range resolved {
		id, to := rowIDs[idx].String(), BlockMarkdown(b.Content)
		if _, ok := texts[id]; ok {
			held[id] = true
			continue
		}
		previous := replaced[id]
		if from, ok := texts[previous]; ok && !held[previous] {
			held[previous] = true
			diff[id] = blockDiff{Action: diffActionUpdate, From: &from, To: &to}
			continue
		}
		diff[id] = blockDiff{Action: diffActionCreate, To: &to}
	}
	for id, from := range texts {
		if !held[id] {
			diff[id] = blockDiff{Action: diffActionDelete, From: &from}
		}
	}
	payload, err := json.Marshal(diff)
	if err != nil {
		return nil, fmt.Errorf("failed to encode document diff: %w", err)
	}
	return payload, nil
}

// replacedInLive maps the blocks of a version written live to the ones they
// replace in the version before it, whose ids texts has: those an earlier
// live save replaced, and those this one does (moves).
func (i *Instance) replacedInLive(
	ctx context.Context,
	q repository.TXQuerier,
	texts map[string]string,
	rowIDs []types.IDV7,
	moves map[string]string,
) (map[string]string, error) {
	if len(texts) == 0 {
		return map[string]string{}, nil
	}
	ancestors, err := q.SelectBlockAncestors(ctx, rowIDs)
	if err != nil {
		i.logger.Warn("failed to read the blocks replaced", zap.Error(err))
		return nil, db.Error(err)
	}
	replaced := make(map[string]string, len(ancestors)+len(moves))
	for _, a := range ancestors {
		if _, ok := texts[a.Previous.String()]; ok && replaced[a.Current.String()] == "" {
			replaced[a.Current.String()] = a.Previous.String()
		}
	}
	maps.Copy(replaced, moves)
	return replaced, nil
}

// rewriteVersion gives a version its new diff and blocks, and marks its
// document updated.
func (i *Instance) rewriteVersion(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	diff json.RawMessage,
	rowIDs []types.IDV7,
) (Version, error) {
	row, err := q.ReplaceDocumentVersion(ctx, &repository.ReplaceDocumentVersionParams{ID: id, Diff: diff})
	if err != nil {
		i.logger.Warn("failed to replace a version written live", zap.Error(err))
		return Version{}, db.Error(err)
	}
	if err = i.linkVersionBlocks(ctx, q, id, rowIDs); err != nil {
		return Version{}, err
	}
	if err = q.TouchDocument(ctx, &repository.TouchDocumentParams{ID: row.Document}); err != nil {
		i.logger.Warn("failed to mark a document updated", zap.Error(err))
		return Version{}, db.Error(err)
	}
	return versionFromDB(row), nil
}

// dropApprovals drops the decisions on a version whose content changed.
func (i *Instance) dropApprovals(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	version int32,
) error {
	n, err := q.DeleteVersionApprovals(
		ctx,
		&repository.DeleteVersionApprovalsParams{Document: doc.ID, Version: version},
	)
	if err != nil {
		i.logger.Warn("failed to drop the approvals of a version written live", zap.Error(err))
		return db.Error(err)
	}
	if n == 0 {
		return nil
	}
	return i.live(ctx, tx, doc.Workspace, EventApprovalsChanged, documentEvent(doc.ID))
}

// runLiveWritingJob ends the live writings expired every
// [liveWritingPeriod] until the module stops.
func (i *Instance) runLiveWritingJob() {
	t := time.NewTicker(liveWritingPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if n, err := i.EndExpiredLiveWritings(i.runningCtx, time.Now()); err != nil {
				i.logger.Warn("live writing job failed", zap.Error(err))
			} else if n > 0 {
				i.logger.Info("ended live writings nobody saved in time", zap.Int("count", n))
			}
		case <-i.runningCtx.Done():
			return
		}
	}
}

// sameBlocks tells whether the blocks kept are all the current ones, in
// the same order.
func sameBlocks(reused []*types.IDV7, current []Block) bool {
	return slices.EqualFunc(reused, current, func(id *types.IDV7, b Block) bool { return id != nil && *id == b.ID })
}

func liveWritingFromDB(r *repository.DocumentsLive) LiveWriting {
	return LiveWriting{
		Document: r.Document, Version: r.Version, Writer: r.Writer, StartedAt: r.StartedAt, ExpiresAt: r.ExpiresAt,
	}
}
