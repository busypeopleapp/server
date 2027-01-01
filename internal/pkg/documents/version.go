package documents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ErrNoSuchVersion is returned when a requested version does not exist.
var ErrNoSuchVersion = errors.New("no such document version")

// Version is a flat read-model for the `documents_versions` row.
type Version struct {
	ID       types.IDV7
	Document types.IDV7
	Version  int32
	Diff     []byte
	// ViaApp is the AI app the version was written with; nil for a
	// member in BusyPeople.
	ViaApp *viaapp.Mark
	// CreatedBy is the member who saved it; null before it was recorded,
	// and once they are deleted or erased from the workspace.
	CreatedBy types.NullIDV7
	CreatedAt time.Time
}

// CreateVersionParams carries the inputs for [Instance.CreateVersion].
//
// `Blocks` materializes the snapshot: each entry corresponds to one
// top-level ProseMirror node. Their resolved row ids are derived
// inside CreateVersion (see id-resolution rules on [NewBlock.ID]) and
// injected into the stored `Content` so subsequent reads round-trip
// with the id present.
//
// The diff payload stored on `documents_versions.diff` is computed
// internally by comparing the supplied blocks against the previous
// version's blocks — purely UX/audit data, never authoritative.
type CreateVersionParams struct {
	Document types.IDV7
	Blocks   []NewBlock
	Actor    *types.IDV7
	// StepsVersion, for a co-editing snapshot, is the step version the
	// content holds (see [Instance.PushSteps]).
	StepsVersion *int32

	// quiet notifies none of the members the version newly mentions: a
	// task comment's body, whose comment notifies them itself.
	quiet bool
	// copied is set when the blocks come from another version or page: the
	// files in them need no scope of an integration.
	copied bool
}

// ListVersionsParams carries the pagination for [Instance.ListVersions].
type ListVersionsParams struct {
	Document types.IDV7

	Limit  int32
	Offset int32
}

// CreateVersion inserts a new immutable snapshot of a document.
//
// The version number is computed under `SELECT ... FOR UPDATE` on the
// parent document row so concurrent writers serialize cleanly — the
// `(document, version)` unique constraint is a belt-and-braces guard.
//
// Block id resolution + diff are computed inside the same transaction
// against the previous version's blocks:
//
//   - For each incoming block, the supplied `ID` is matched against
//     the previous version's block ids. A match with identical text
//     reuses the existing row (no new insert, no diff entry). A match
//     with different text inserts a fresh row with a fresh id; the
//     diff entry is keyed by the new id with value
//     "<prev_text> => <new_text>". A miss (or absent id) inserts a
//     new row; for a missing id the server generates one, for a
//     stale paste the supplied id is kept. The added diff entry is
//     keyed by the resolved id with value "" => "<new_text>".
//   - Previous-version blocks whose ids are not referenced by the
//     incoming set become removed entries keyed by the old id with
//     value "<old_text> => "".
//
// The resolved id is injected into the stored `Content` so reads
// later surface it inside the ProseMirror JSON. The full operation
// is atomic — any failure rolls back the partial inserts.
func (i *Instance) CreateVersion(
	ctx context.Context,
	params CreateVersionParams,
	tx ...pgx.Tx,
) (Version, error) {
	if err := validateNewBlocks(params.Blocks); err != nil {
		return Version{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Version{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	// Row-lock the document so two concurrent CreateVersion calls
	// can't both compute the same `next` and race on the unique index.
	docRow, err := q.SelectDocumentByIDForUpdate(ctx, params.Document)
	if db.IsErrNotFound(err) {
		return Version{}, ErrNoSuchDocument
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to lock document for version create")
		return Version{}, db.Error(err)
	}

	if err = i.requireChangeable(ctx, q, documentFromDB(docRow)); err != nil {
		return Version{}, err
	}

	maxVersion, err := q.SelectMaxDocumentVersion(ctx, params.Document)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read max document version")
		return Version{}, db.Error(err)
	}
	next := maxVersion + 1

	prevBlocks, err := i.loadPreviousVersionBlocks(ctx, q, params.Document, maxVersion)
	if err != nil {
		return Version{}, err
	}

	blocks, err := i.prepareBlocks(ctx, q, tx[0], docRow, params, prevBlocks)
	if err != nil {
		return Version{}, err
	}
	if blocks, err = i.followReplacedBlocks(ctx, q, blocks, prevBlocks); err != nil {
		return Version{}, err
	}
	if blocks, err = i.freeTakenBlockIDs(ctx, q, blocks, prevBlocks); err != nil {
		return Version{}, err
	}

	resolved, reusedRowByIdx, diff, err := resolveBlocksAndDiff(blocks, prevBlocks)
	if err != nil {
		return Version{}, err
	}

	rowIDs, err := i.insertResolvedBlocks(ctx, q, resolved, reusedRowByIdx, params.Actor)
	if err != nil {
		return Version{}, err
	}

	versionRow, err := i.insertVersion(ctx, q, params.Document, next, diff, rowIDs, params.Actor)
	if err != nil {
		return Version{}, err
	}
	if err = i.afterVersion(ctx, q, tx[0], docRow, mentionVersion{
		number: next, blocks: resolved, rowIDs: rowIDs, previous: prevBlocks, actor: params.Actor,
		stepsVersion: params.StepsVersion, moves: blockMoves(blocks, resolved, prevBlocks), quiet: params.quiet,
	}); err != nil {
		return Version{}, err
	}

	if err = i.endLiveWriting(ctx, q, tx[0], docRow); err != nil {
		return Version{}, err
	}
	v := versionFromDB(versionRow)
	if err = i.announceVersion(ctx, tx[0], docRow, v, params.Actor); err != nil {
		return Version{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Version{}, err
	}
	VersionsCreatedTotal.Inc()
	return v, nil
}

// announceVersion tells about a version created: its live event, the
// page.updated integration change, and the `update` activity on the
// document subject (a new version is a content update).
func (i *Instance) announceVersion(
	ctx context.Context,
	tx pgx.Tx,
	docRow *repository.Document,
	v Version,
	actor *types.IDV7,
) error {
	if err := i.publishVersionCreated(ctx, tx, v, docRow.Workspace, actor); err != nil {
		return err
	}
	if err := i.pageChange(ctx, tx, documentFromDB(docRow), integrationevents.PageUpdated,
		[]string{integrationevents.ChangeContent}, pageVersion{Version: v.Version}); err != nil {
		return err
	}
	return i.recordActivity(ctx, tx, documentFromDB(docRow), repository.ProjectActivityActionUpdate, actor)
}

// followReplacedBlocks gives blocks sent with an id an earlier save
// replaced the id of the block that replaced it, within 100 edits: an
// edited block gets a new id on each save, which a client that does not
// reload (or co-edits, seeing only steps) keeps sending. The save then
// reads as an edit of that block, keeping its history. A replacing block
// already sent, or claimed by another, is left alone.
func (i *Instance) followReplacedBlocks(
	ctx context.Context,
	q repository.TXQuerier,
	blocks []NewBlock,
	prev []Block,
) ([]NewBlock, error) {
	inPrev := make(map[types.IDV7]bool, len(prev))
	current := make([]types.IDV7, 0, len(prev))
	for _, b := range prev {
		inPrev[b.ID] = true
		current = append(current, b.ID)
	}
	var stale []types.IDV7
	claimed := map[types.IDV7]bool{}
	for _, b := range blocks {
		switch {
		case b.ID.Valid && inPrev[b.ID.IDV7]:
			claimed[b.ID.IDV7] = true
		case b.givenID && b.ID.Valid:
			stale = append(stale, b.ID.IDV7)
		}
	}
	if len(stale) == 0 || len(current) == 0 {
		return blocks, nil
	}
	rows, err := q.SelectBlockSuccessors(ctx, &repository.SelectBlockSuccessorsParams{Stale: stale, Current: current})
	if err != nil {
		i.logger.Warn("failed to follow replaced blocks", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 {
		return blocks, nil
	}
	successor := make(map[types.IDV7]types.IDV7, len(rows))
	for _, r := range rows {
		successor[r.Stale] = r.Current
	}
	out := slices.Clone(blocks)
	for idx, b := range out {
		next, ok := successor[b.ID.IDV7]
		if !b.givenID || !b.ID.Valid || inPrev[b.ID.IDV7] || !ok || claimed[next] {
			continue
		}
		content, errID := injectBlockID(b.Content, next)
		if errID != nil {
			return nil, errID
		}
		claimed[next] = true
		out[idx].ID, out[idx].Content = types.NewNullIDV7FromIDV7(&next), content
	}
	return out, nil
}

// freeTakenBlockIDs drops the ids of new blocks (not in the previous
// version) that another block already has: one pasted from another page,
// back from an undo, or sent by a co-editor behind. They get fresh ids,
// as blocks without one do: block ids are unique across documents.
func (i *Instance) freeTakenBlockIDs(
	ctx context.Context,
	q repository.TXQuerier,
	blocks []NewBlock,
	prev []Block,
) ([]NewBlock, error) {
	inPrev := make(map[types.IDV7]bool, len(prev))
	for _, b := range prev {
		inPrev[b.ID] = true
	}
	var candidates []types.IDV7
	for _, b := range blocks {
		if b.givenID && b.ID.Valid && !inPrev[b.ID.IDV7] {
			candidates = append(candidates, b.ID.IDV7)
		}
	}
	if len(candidates) == 0 {
		return blocks, nil
	}
	taken, err := q.SelectTakenBlockIDs(ctx, candidates)
	if err != nil {
		i.logger.Warn("failed to check new block ids", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(taken) == 0 {
		return blocks, nil
	}
	out := slices.Clone(blocks)
	for idx, b := range out {
		if b.ID.Valid && !inPrev[b.ID.IDV7] && slices.Contains(taken, b.ID.IDV7) {
			out[idx].ID = types.NullIDV7{}
		}
	}
	return out, nil
}

// insertVersion inserts a version of a document, links its blocks and
// marks the document updated.
func (i *Instance) insertVersion(
	ctx context.Context,
	q repository.TXQuerier,
	document types.IDV7,
	number int32,
	diff json.RawMessage,
	rowIDs []types.IDV7,
	actor *types.IDV7,
) (*repository.DocumentsVersion, error) {
	app, appName := viaapp.Columns(ctx)
	versionRow, err := q.InsertDocumentVersion(ctx, &repository.InsertDocumentVersionParams{
		Document:   document,
		Version:    number,
		Diff:       diff,
		ViaApp:     app,
		ViaAppName: appName,
		CreatedBy:  types.NewNullIDV7FromIDV7(actor),
	})
	if db.IsUniqueViolation(err) {
		// Should be impossible under the row lock, but if it happens
		// (e.g. another tx skipped the lock) surface it cleanly.
		return nil, fmt.Errorf("version %d already exists for document %s", number, document)
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert document version")
		return nil, db.Error(err)
	}
	if err = i.linkVersionBlocks(ctx, q, versionRow.ID, rowIDs); err != nil {
		return nil, err
	}
	if err = q.TouchDocument(ctx, &repository.TouchDocumentParams{
		ID: document, ViaApp: app, ViaAppName: appName,
	}); err != nil {
		i.logger.Warn("failed to mark a document updated", zap.Error(err))
		return nil, db.Error(err)
	}
	return versionRow, nil
}

// loadPreviousVersionBlocks fetches the blocks of `prevVersion` of
// `doc` ordered by their position in that version. Returns an empty
// slice when `prevVersion` is 0 (no previous version exists — the
// first user-supplied save sees a clean slate). Any other error is
// surfaced as [db.ErrDB] with the original cause logged.
func (i *Instance) loadPreviousVersionBlocks(
	ctx context.Context,
	q repository.TXQuerier,
	doc types.IDV7,
	prevVersion int32,
) ([]Block, error) {
	if prevVersion == 0 {
		return nil, nil
	}
	verRow, err := q.SelectDocumentVersionByNumber(ctx, &repository.SelectDocumentVersionByNumberParams{
		Document: doc,
		Version:  prevVersion,
	})
	if db.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load previous document version")
		return nil, db.Error(err)
	}
	rows, err := q.SelectDocumentVersionBlocks(ctx, verRow.ID)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load previous document version blocks")
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, func(r *repository.SelectDocumentVersionBlocksRow) Block {
		return Block{
			ID:          r.ID,
			BlockType:   r.BlockType,
			Content:     r.Content,
			TextContent: pgTextToPtr(r.TextContent),
			CreatedBy:   r.CreatedBy,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
			File:        r.File,
			Order:       r.BlockOrder,
		}
	}), nil
}

// insertResolvedBlocks materializes `blocks` into `documents_blocks`,
// honoring per-index reuse — when `reusedRowByIdx[i]` is non-nil the
// existing row id is returned as-is and no insert is issued. Mirrors
// [Instance.insertBlocks] for the non-reuse path.
func (i *Instance) insertResolvedBlocks(
	ctx context.Context,
	q repository.TXQuerier,
	blocks []NewBlock,
	reusedRowByIdx []*types.IDV7,
	actor *types.IDV7,
) ([]types.IDV7, error) {
	ids := make([]types.IDV7, len(blocks))
	for idx, b := range blocks {
		if reusedRowByIdx[idx] != nil {
			ids[idx] = *reusedRowByIdx[idx]
			continue
		}
		dbParams := &repository.InsertDocumentBlockParams{
			BlockType: b.BlockType,
			Content:   b.Content,
			ID:        b.ID,
			File:      b.file,
		}
		// text_content is the Markdown rendition of the block,
		// derived from the same input the row stores so FTS and the
		// diff layer always see the same text.
		if md := BlockMarkdown(b.Content); md != "" {
			dbParams.TextContent = db.FromString(md)
		}
		if actor != nil {
			dbParams.CreatedBy = types.NewNullIDV7FromIDV7(actor)
		}
		dbParams.ViaApp, dbParams.ViaAppName = viaapp.Columns(ctx)
		row, err := q.InsertDocumentBlock(ctx, dbParams)
		if err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to insert document block")
			return nil, db.Error(err)
		}
		if len(b.files) > 0 {
			if err = q.InsertDocumentBlockFiles(ctx, &repository.InsertDocumentBlockFilesParams{
				Block: row.ID, Files: b.files,
			}); err != nil {
				i.logger.With(zap.Error(err)).Warn("failed to record the files of a document block")
				return nil, db.Error(err)
			}
		}
		ids[idx] = row.ID
	}
	return ids, nil
}

// GetVersion retrieves a version by id.
func (i *Instance) GetVersion(
	ctx context.Context,
	id types.IDV7,
	tx ...pgx.Tx,
) (Version, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectDocumentVersionByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Version{}, ErrNoSuchVersion
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get document version")
		return Version{}, db.Error(err)
	}
	return versionFromDB(row), nil
}

// GetVersionBlocks returns the blocks of a version in display order
// (`block_order ASC, id ASC`). The `Order` field of every returned
// block is populated from the join row.
//
// Each block's `Content` is post-processed through [injectBlockID]
// against the row's `id` so callers always see the block id inside
// the ProseMirror JSON, even for rows whose content predates the
// id-aware write path. Malformed stored content is left as-is and
// logged — better to surface a recoverable block than to fail the
// whole read.
func (i *Instance) GetVersionBlocks(
	ctx context.Context,
	versionID types.IDV7,
	tx ...pgx.Tx,
) ([]Block, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectDocumentVersionBlocks(ctx, versionID)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list document version blocks")
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, func(r *repository.SelectDocumentVersionBlocksRow) Block {
		content := r.Content
		if ensured, ierr := injectBlockID(content, r.ID); ierr == nil {
			content = ensured
		} else {
			i.logger.With(zap.Error(ierr), zap.Stringer("block", r.ID)).
				Warn("failed to ensure block id in content; serving raw content")
		}
		return Block{
			ID:          r.ID,
			BlockType:   r.BlockType,
			Content:     content,
			TextContent: pgTextToPtr(r.TextContent),
			CreatedBy:   r.CreatedBy,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
			File:        r.File,
			Order:       r.BlockOrder,
		}
	}), nil
}

// ListVersions returns versions of a document ordered newest-first.
// Pagination via Limit/Offset + window full_count.
func (i *Instance) ListVersions(
	ctx context.Context,
	params ListVersionsParams,
	tx ...pgx.Tx,
) ([]Version, int64, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectDocumentVersions(ctx, &repository.SelectDocumentVersionsParams{
			Document: params.Document,
			Limit:    params.Limit,
			Offset:   params.Offset,
		})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list document versions")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectDocumentVersionsRow) Version {
		return Version{
			ID:        r.ID,
			Document:  r.Document,
			Version:   r.Version,
			Diff:      r.Diff,
			ViaApp:    viaapp.FromColumns(r.ViaApp, r.ViaAppName),
			CreatedBy: r.CreatedBy,
			CreatedAt: r.CreatedAt,
		}
	}), total, nil
}

func (i *Instance) publishVersionCreated(
	ctx context.Context,
	tx pgx.Tx,
	v Version,
	workspace types.IDV7,
	actor *types.IDV7,
) error {
	if _, err := i.broker.Publish(
		ctx, broker.ChannelNormal,
		messages.NewDocumentVersionCreated(v.ID, v.Document, workspace, v.Version, actor),
		broker.WithTX(tx),
	); err != nil {
		return fmt.Errorf("failed to publish document version created message: %w", err)
	}
	return i.live(ctx, tx, workspace, EventVersionCreated, documentEvent(v.Document))
}

// prepareBlocks checks a version's blocks against the document's profile,
// giving block nodes unique ids, refuses quotes of private chats and files an
// integration may not add to the previous version, resolves their files and linked to-dos,
// records what the version references (and, for a page, the tasks of its
// to-dos).
func (i *Instance) prepareBlocks(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	params CreateVersionParams,
	previous []Block,
) ([]NewBlock, error) {
	checked, err := CheckBlocks(Profile(doc.Profile), params.Blocks)
	if err != nil {
		return nil, err
	}
	if err = i.refusePrivateQuotes(ctx, q, checked); err != nil {
		return nil, err
	}
	if !params.copied {
		if err = checkFilesScope(ctx, checked, previous); err != nil {
			return nil, err
		}
	}
	resolved, err := i.resolveFileBlocks(ctx, tx, doc.Workspace, checked)
	if err != nil {
		return nil, err
	}
	resolved, tasks, dueDates, err := i.resolveTodos(ctx, tx, doc.Workspace, resolved)
	if err != nil {
		return nil, err
	}
	if err = i.syncTodoDueDates(ctx, tx, dueDates, params.Actor); err != nil {
		return nil, err
	}
	if doc.Profile == repository.DocumentProfilePage {
		if err = i.syncTodoLinks(ctx, q, doc.ID, tasks, params.Actor); err != nil {
			return nil, err
		}
	}
	if err = i.storeReferences(ctx, q, doc.Workspace, doc.ID, CollectReferences(resolved)); err != nil {
		return nil, err
	}
	return resolved, nil
}

func versionFromDB(r *repository.DocumentsVersion) Version {
	return Version{
		ID:        r.ID,
		Document:  r.Document,
		Version:   r.Version,
		Diff:      r.Diff,
		ViaApp:    viaapp.FromColumns(r.ViaApp, r.ViaAppName),
		CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt,
	}
}

// linkVersionBlocks attaches blocks to a version, in order.
func (i *Instance) linkVersionBlocks(
	ctx context.Context,
	q repository.TXQuerier,
	version types.IDV7,
	blocks []types.IDV7,
) error {
	for idx, blockID := range blocks {
		if err := q.InsertDocumentVersionBlock(ctx, &repository.InsertDocumentVersionBlockParams{
			DocumentVersion: version,
			BlockID:         blockID,
			BlockOrder:      int32(idx),
		}); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to link block to document version")
			return db.Error(err)
		}
	}
	return nil
}
