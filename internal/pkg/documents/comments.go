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

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// NotificationComment is the kind of the notification of a comment; its
// data is the page, the thread and the comment.
const NotificationComment = "document.comment"

// MaxQuote is the longest quoted text of a thread, in characters.
const MaxQuote = 1000

var (
	// ErrNoSuchThread is returned when a thread is not one of the page.
	ErrNoSuchThread = errors.New("no such thread")
	// ErrNoSuchComment is returned when a comment is not one of the page,
	// or is deleted.
	ErrNoSuchComment = errors.New("no such comment")
)

// ThreadAnchor is what a thread is opened on.
type ThreadAnchor string

const (
	// AnchorText is a thread on text: comment marks name it (it has a
	// quote).
	AnchorText ThreadAnchor = "text"
	// AnchorBlock is a thread on a whole top-level block (a block, no
	// quote): a widget, a diagram, an image, any block.
	AnchorBlock ThreadAnchor = "block"
	// AnchorPage is a thread on the whole page (neither), or one detached
	// from the text or block an edit replaced, which keeps its quote.
	AnchorPage ThreadAnchor = "page"
)

// Thread is a comment thread of a page or of a task, with its comments.
// The fields about where it is in the page (Anchor, Block, Quote,
// resolution, Orphaned) are a page thread's; StatusChange a task
// thread's.
type Thread struct {
	ID types.IDV7
	// Document is the page of a page thread, Task the task of a task
	// thread: one of them is set.
	Document types.NullIDV7
	Task     types.NullIDV7
	Anchor   ThreadAnchor
	// Block is the block it is on, its current id: saves replacing the
	// block move the thread. BlockIDs are that id, then the ids the block
	// had before (100 at most), for a client still holding one.
	Block      types.NullIDV7
	BlockIDs   []types.IDV7
	Quote      *string
	CreatedBy  types.NullIDV7
	CreatedAt  time.Time
	ResolvedAt *time.Time
	ResolvedBy types.NullIDV7
	// Orphaned tells a version saved after the thread no longer holds what
	// it is on: its marked text (text), or its block (block); a thread on
	// the whole page never is.
	Orphaned bool
	// StatusChange is the status change a task thread was opened on; nil
	// without one.
	StatusChange *StatusChange
	Comments     []Comment
}

// Comment is a comment of a thread. Its body is a document of the
// `comment` profile, which keeps no history: an edit replaces it. A
// deleted comment has none to show.
type Comment struct {
	ID        types.IDV7
	Thread    types.IDV7
	Body      types.IDV7
	Author    types.NullIDV7
	CreatedAt time.Time
	EditedAt  *time.Time
	DeletedAt *time.Time
	// ViaApp is the AI app the comment was written with, EditedViaApp the
	// one of its latest edit: nil for a member in BusyPeople, and
	// EditedViaApp for a comment never edited. Set on the comments the
	// methods return, but deleted ones.
	ViaApp       *viaapp.Mark
	EditedViaApp *viaapp.Mark
	// Reactions are the emoji members reacted with, in the order they were
	// first used. Set like ViaApp.
	Reactions []Reaction

	// document is the page of a page comment, task the task of a task
	// comment.
	document types.IDV7
	task     *projects.Task
}

// CreateThreadParams carries a new thread and its first comment.
type CreateThreadParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	Block     types.NullIDV7
	Quote     *string
	Body      []NewBlock
	Actor     *types.IDV7
}

// commentData is the data of a comment notification.
type commentData struct {
	Document types.IDV7 `json:"document"`
	Thread   types.IDV7 `json:"thread"`
	Comment  types.IDV7 `json:"comment"`
}

// CommentTarget is where a comment is: its thread, and the page or the task
// the thread is on (one of them is set).
type CommentTarget struct {
	Thread   types.IDV7
	Document types.NullIDV7
	Task     types.NullIDV7
}

// CommentTargets returns where comments are, by the document of their body;
// one that is no comment's body is left out. It checks no access: ask for
// the bodies the caller sees (see [Instance.DocumentLevels]).
func (i *Instance) CommentTargets(
	ctx context.Context,
	bodies []types.IDV7,
) (map[types.IDV7]CommentTarget, error) {
	rows, err := i.db.Read().GetRepository().SelectCommentTargets(ctx, bodies)
	if err != nil {
		i.logger.Warn("failed to read where comments are", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make(map[types.IDV7]CommentTarget, len(rows))
	for _, r := range rows {
		out[r.Body] = CommentTarget{Thread: r.Thread, Document: r.Document, Task: r.Task}
	}
	return out, nil
}

// Threads lists the threads of a page, oldest first, with their comments.
func (i *Instance) Threads(ctx context.Context, document types.IDV7) ([]Thread, error) {
	q := i.db.Read().GetRepository()
	rows, err := q.SelectThreads(ctx, document)
	if err != nil {
		i.logger.Warn("failed to list threads", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 {
		return []Thread{}, nil
	}
	ids := slicesteroid.Map(rows, func(r *repository.DocumentsThread) types.IDV7 { return r.ID })
	comments, err := q.SelectThreadComments(ctx, ids)
	if err != nil {
		i.logger.Warn("failed to list comments", zap.Error(err))
		return nil, db.Error(err)
	}
	latest, err := i.latestMarks(ctx, q, document)
	if err != nil {
		return nil, err
	}
	out := make([]Thread, len(rows))
	for idx, r := range rows {
		out[idx] = threadFromDB(r)
		out[idx].Orphaned = latest.orphans(out[idx])
		for _, c := range comments {
			if c.Thread == r.ID {
				out[idx].Comments = append(out[idx].Comments, commentFromDB(c))
			}
		}
	}
	if err = i.currentThreadBlocks(ctx, q, latest, out); err != nil {
		return nil, err
	}
	if err = i.threadsDetails(ctx, q, out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateThread opens a thread on a page, with its first comment: on text
// (a quote; the client then marks the text with it), on a whole block (a
// block, no quote; nothing to mark, so commenters open them without
// co-editing), or on the whole page. A block sent with an id a save
// replaced is the block that replaced it; a block thread on a block the
// page does not hold is ErrNoSuchBlock. Notifies the page's owners.
func (i *Instance) CreateThread(ctx context.Context, params CreateThreadParams) (Thread, error) {
	if params.Quote != nil && len([]rune(*params.Quote)) > MaxQuote {
		params.Quote = new(string([]rune(*params.Quote)[:MaxQuote]))
	}
	var out Thread
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, params.Workspace, params.Document); err != nil {
			return err
		}
		block, err := i.threadBlock(ctx, q, params)
		if err != nil {
			return err
		}
		params.Block = block
		row, err := q.InsertThread(ctx, &repository.InsertThreadParams{
			Workspace: params.Workspace, Document: params.Document, Block: params.Block,
			Quote: db.FromStringPTR(params.Quote), CreatedBy: types.NewNullIDV7FromIDV7(params.Actor),
		})
		if err != nil {
			i.logger.Warn("failed to open a thread", zap.Error(err))
			return db.Error(err)
		}
		out = threadFromDB(row)
		c, err := i.addComment(ctx, q, tx, params.Workspace, row.ID, params.Body, params.Actor, false)
		if err != nil {
			return err
		}
		c.document = params.Document
		out.Comments = []Comment{c}
		owners, err := q.SelectDocumentOwners(ctx, params.Document)
		if err != nil {
			i.logger.Warn("failed to read page owners", zap.Error(err))
			return db.Error(err)
		}
		if err = i.notifyComment(ctx, q, tx, row, c, owners); err != nil {
			return err
		}
		if err = i.pageCommented(ctx, tx, params.Workspace, params.Document, c, params.Actor); err != nil {
			return err
		}
		if err = i.commentMentioned(ctx, tx, params.Workspace, c, params.Body, nil); err != nil {
			return err
		}
		return i.live(ctx, tx, params.Workspace, EventCommentsChanged, documentEvent(params.Document))
	})
	return out, err
}

// Reply adds a comment to a thread of a page, and notifies the thread's
// participants.
func (i *Instance) Reply(
	ctx context.Context,
	workspace, document, thread types.IDV7,
	body []NewBlock,
	actor *types.IDV7,
) (Comment, error) {
	var out Comment
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		row, err := i.pageThread(ctx, q, workspace, document, thread)
		if err != nil {
			return err
		}
		participants, err := q.SelectThreadParticipants(ctx, thread)
		if err != nil {
			i.logger.Warn("failed to read thread participants", zap.Error(err))
			return db.Error(err)
		}
		if out, err = i.addComment(ctx, q, tx, workspace, thread, body, actor, false); err != nil {
			return err
		}
		out.document = document
		if err = i.notifyComment(ctx, q, tx, row, out, participants); err != nil {
			return err
		}
		if err = i.pageCommented(ctx, tx, workspace, document, out, actor); err != nil {
			return err
		}
		if err = i.commentMentioned(ctx, tx, workspace, out, body, nil); err != nil {
			return err
		}
		return i.live(ctx, tx, workspace, EventCommentsChanged, documentEvent(document))
	})
	return out, err
}

// Comment returns a comment of a page.
func (i *Instance) Comment(ctx context.Context, workspace, document, id types.IDV7) (Comment, error) {
	q := i.db.Read().GetRepository()
	c, err := q.SelectComment(ctx, id)
	if db.IsErrNotFound(err) {
		return Comment{}, ErrNoSuchComment
	}
	if err != nil {
		i.logger.Warn("failed to read a comment", zap.Error(err))
		return Comment{}, db.Error(err)
	}
	if _, err = i.pageThread(ctx, q, workspace, document, c.Thread); err != nil {
		return Comment{}, ErrNoSuchComment
	}
	if c.DeletedAt.Valid {
		return Comment{}, ErrNoSuchComment
	}
	out := commentFromDB(c)
	out.document = document
	if err = i.commentsDetails(ctx, q, []*Comment{&out}); err != nil {
		return Comment{}, err
	}
	return out, nil
}

// EditComment replaces the body of a comment of a page or of a task: its
// previous version is dropped.
func (i *Instance) EditComment(ctx context.Context, workspace types.IDV7, c Comment, body []NewBlock,
	actor *types.IDV7,
) error {
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		before, err := i.mentioningBefore(ctx, q, c, body)
		if err != nil {
			return err
		}
		if _, err = i.CreateVersion(
			ctx,
			CreateVersionParams{Document: c.Body, Blocks: body, Actor: actor, quiet: c.task != nil},
			tx,
		); err != nil {
			return err
		}
		if err = i.commentMentioned(ctx, tx, workspace, c, body, before); err != nil {
			return err
		}
		if err = q.DeleteCommentPreviousVersions(ctx, c.Body); err != nil {
			i.logger.Warn("failed to drop the previous version of a comment", zap.Error(err))
			return db.Error(err)
		}
		if err = q.MarkCommentEdited(ctx, c.ID); err != nil {
			i.logger.Warn("failed to mark a comment edited", zap.Error(err))
			return db.Error(err)
		}
		if c.task != nil {
			return i.publishTaskComment(ctx, q, tx, *c.task, c, EventTaskCommentUpdated)
		}
		return i.live(ctx, tx, workspace, EventCommentsChanged, documentEvent(c.document))
	})
}

// DeleteComment deletes a comment of a page or of a task: it stays in its
// thread, without a body to show. A task thread whose comments are all
// deleted is deleted, with their bodies.
func (i *Instance) DeleteComment(ctx context.Context, workspace types.IDV7, c Comment) error {
	return i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if err := q.MarkCommentDeleted(ctx, c.ID); err != nil {
			i.logger.Warn("failed to delete a comment", zap.Error(err))
			return db.Error(err)
		}
		if c.task == nil {
			return i.live(ctx, tx, workspace, EventCommentsChanged, documentEvent(c.document))
		}
		if err := i.dropEmptyThread(ctx, q, c.Thread); err != nil {
			return err
		}
		return i.publishTaskComment(ctx, q, tx, *c.task, c, EventTaskCommentDeleted)
	})
}

// ResolveThread resolves a thread of a page, or reopens it.
func (i *Instance) ResolveThread(
	ctx context.Context,
	workspace, document, thread types.IDV7,
	resolved bool,
	actor *types.IDV7,
) (Thread, error) {
	var out Thread
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.pageThread(ctx, q, workspace, document, thread); err != nil {
			return err
		}
		row, err := q.SetThreadResolved(ctx, &repository.SetThreadResolvedParams{
			ID: thread, Resolved: resolved, Actor: types.NewNullIDV7FromIDV7(actor),
		})
		if err != nil {
			i.logger.Warn("failed to resolve a thread", zap.Error(err))
			return db.Error(err)
		}
		out = threadFromDB(row)
		return i.live(ctx, tx, workspace, EventCommentsChanged, documentEvent(document))
	})
	return out, err
}

// LatestContent returns the ProseMirror content of a document's latest
// version; an empty doc without one.
func (i *Instance) LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error) {
	q := i.db.Read().GetRepository()
	latest, err := q.SelectMaxDocumentVersion(ctx, id)
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return nil, db.Error(err)
	}
	blocks, err := i.loadPreviousVersionBlocks(ctx, q, id, latest)
	if err != nil {
		return nil, err
	}
	return BuildProseMirror(blocks)
}

// DescribeComment reads a comment notification in an email.
func (i *Instance) DescribeComment(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data commentData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	d, err := i.Get(ctx, data.Document, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	if actor == "" {
		return documentLine(l, mailing.ItemComment, d.Name, l.Get("New comment in %s", d.Name)), true
	}
	return documentLine(l, mailing.ItemComment, d.Name, l.Get("%s commented in %s", actor, d.Name)), true
}

// addComment creates a comment's body document and its first version, and
// the comment. A quiet body notifies none of the members it mentions.
func (i *Instance) addComment(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	workspace, thread types.IDV7,
	body []NewBlock,
	actor *types.IDV7,
	quiet bool,
) (Comment, error) {
	d, err := i.insert(ctx, q, &repository.InsertDocumentParams{
		Workspace: workspace, Profile: repository.DocumentProfileComment, Name: "",
		CreatedBy: types.NewNullIDV7FromIDV7(actor),
	})
	if err != nil {
		return Comment{}, err
	}
	row, err := q.InsertComment(ctx, &repository.InsertCommentParams{
		Thread: thread, Body: d.ID, Author: types.NewNullIDV7FromIDV7(actor),
	})
	if err != nil {
		i.logger.Warn("failed to add a comment", zap.Error(err))
		return Comment{}, db.Error(err)
	}
	if _, err = i.CreateVersion(
		ctx,
		CreateVersionParams{Document: d.ID, Blocks: body, Actor: actor, quiet: quiet},
		tx,
	); err != nil {
		return Comment{}, err
	}
	out := commentFromDB(row)
	out.ViaApp = viaapp.FromContext(ctx)
	return out, nil
}

// notifyComment notifies some members of a comment, but its author, among
// those who see the page.
func (i *Instance) notifyComment(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	thread *repository.DocumentsThread,
	c Comment,
	users []types.IDV7,
) error {
	users = slices.DeleteFunc(slices.Clone(users), func(u types.IDV7) bool {
		return c.Author.Valid && u == c.Author.IDV7
	})
	if len(users) == 0 {
		return nil
	}
	doc, err := q.SelectDocumentByID(ctx, thread.Document.IDV7)
	if err != nil {
		i.logger.Warn("failed to read a commented page", zap.Error(err))
		return db.Error(err)
	}
	active, err := q.SelectActiveMembersAmong(ctx, &repository.SelectActiveMembersAmongParams{
		Workspace: thread.Workspace, Users: users,
	})
	if err != nil {
		i.logger.Warn("failed to read active members", zap.Error(err))
		return db.Error(err)
	}
	if users, err = i.seeing(ctx, tx, documentFromDB(doc), active, map[types.IDV7]bool{}); err != nil ||
		len(users) == 0 {
		return err
	}
	data, err := json.Marshal(commentData{Document: thread.Document.IDV7, Thread: thread.ID, Comment: c.ID})
	if err != nil {
		return fmt.Errorf("failed to encode a comment: %w", err)
	}
	var actor *types.IDV7
	if c.Author.Valid {
		actor = &c.Author.IDV7
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: thread.Workspace, Users: users, Kind: NotificationComment, Data: data,
		Key: NotificationComment + ":" + c.ID.String(), Actor: actor,
	}); err != nil {
		return fmt.Errorf("failed to notify a comment: %w", err)
	}
	return nil
}

// pageThread returns a thread of a page of a workspace.
func (i *Instance) pageThread(
	ctx context.Context,
	q repository.Querier,
	workspace, document, thread types.IDV7,
) (*repository.DocumentsThread, error) {
	row, err := q.SelectThread(ctx, thread)
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchThread
	}
	if err != nil {
		i.logger.Warn("failed to read a thread", zap.Error(err))
		return nil, db.Error(err)
	}
	if row.Workspace != workspace || !row.Document.Valid || row.Document.IDV7 != document {
		return nil, ErrNoSuchThread
	}
	return row, nil
}

// threadMarks is what a page's latest version holds of its threads: the
// threads its comment marks name, and its top-level blocks.
type threadMarks struct {
	marked  []types.IDV7
	blocks  []types.IDV7
	savedAt *time.Time
}

// orphans tells a thread lost what it is on in a version saved after it:
// its marked text, or its block. A thread on the whole page never is.
func (m threadMarks) orphans(t Thread) bool {
	if m.savedAt == nil || !m.savedAt.After(t.CreatedAt) {
		return false
	}
	switch t.Anchor {
	case AnchorText:
		return !slices.Contains(m.marked, t.ID)
	case AnchorBlock:
		return !slices.Contains(m.blocks, t.Block.IDV7)
	case AnchorPage:
		return false
	}
	return false
}

// latestMarks reads what a page's latest version holds of its threads;
// nothing before any version.
func (i *Instance) latestMarks(ctx context.Context, q repository.Querier, document types.IDV7) (threadMarks, error) {
	latest, err := q.SelectMaxDocumentVersion(ctx, document)
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return threadMarks{}, db.Error(err)
	}
	if latest == 0 {
		return threadMarks{}, nil
	}
	v, err := q.SelectDocumentVersionByNumber(ctx, &repository.SelectDocumentVersionByNumberParams{
		Document: document, Version: latest,
	})
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return threadMarks{}, db.Error(err)
	}
	blocks, err := q.SelectDocumentVersionBlocks(ctx, v.ID)
	if err != nil {
		i.logger.Warn("failed to read the latest document blocks", zap.Error(err))
		return threadMarks{}, db.Error(err)
	}
	out := threadMarks{savedAt: &v.CreatedAt}
	for _, b := range blocks {
		out.blocks = append(out.blocks, b.ID)
		if node, errNode := decodeNode(b.Content); errNode == nil {
			walkCommentMarks(node, &out.marked)
		}
	}
	return out, nil
}

// currentThreadBlocks gives threads on a block the page no longer holds the
// block that replaced it, when there is one (a thread from before saves
// moved them), and the ids each block had before.
func (i *Instance) currentThreadBlocks(
	ctx context.Context,
	q repository.Querier,
	latest threadMarks,
	threads []Thread,
) error {
	if err := i.followThreadBlocks(ctx, q, latest, threads); err != nil {
		return err
	}
	return i.threadBlockIDs(ctx, q, threads)
}

// followThreadBlocks moves threads on a block the page no longer holds to
// the block that replaced it, when there is one.
func (i *Instance) followThreadBlocks(
	ctx context.Context,
	q repository.Querier,
	latest threadMarks,
	threads []Thread,
) error {
	var stale []types.IDV7
	for _, t := range threads {
		if t.Block.Valid && !slices.Contains(latest.blocks, t.Block.IDV7) && !slices.Contains(stale, t.Block.IDV7) {
			stale = append(stale, t.Block.IDV7)
		}
	}
	if len(stale) == 0 || len(latest.blocks) == 0 {
		return nil
	}
	rows, err := q.SelectBlockSuccessors(ctx, &repository.SelectBlockSuccessorsParams{
		Stale: stale, Current: latest.blocks,
	})
	if err != nil {
		i.logger.Warn("failed to follow thread blocks", zap.Error(err))
		return db.Error(err)
	}
	successor := make(map[types.IDV7]types.IDV7, len(rows))
	for _, r := range rows {
		successor[r.Stale] = r.Current
	}
	for idx := range threads {
		if next, ok := successor[threads[idx].Block.IDV7]; ok && threads[idx].Block.Valid {
			threads[idx].Block, threads[idx].Orphaned = types.NewNullIDV7FromIDV7(&next), false
		}
	}
	return nil
}

// threadBlockIDs gives threads on a block the ids their block had before.
func (i *Instance) threadBlockIDs(ctx context.Context, q repository.Querier, threads []Thread) error {
	var current []types.IDV7
	for _, t := range threads {
		if t.Block.Valid && !slices.Contains(current, t.Block.IDV7) {
			current = append(current, t.Block.IDV7)
		}
	}
	if len(current) == 0 {
		return nil
	}
	rows, err := q.SelectBlockAncestors(ctx, current)
	if err != nil {
		i.logger.Warn("failed to read the ids of thread blocks", zap.Error(err))
		return db.Error(err)
	}
	previous := map[types.IDV7][]types.IDV7{}
	for _, r := range rows {
		previous[r.Current] = append(previous[r.Current], r.Previous)
	}
	for idx := range threads {
		if threads[idx].Block.Valid {
			threads[idx].BlockIDs = append([]types.IDV7{threads[idx].Block.IDV7}, previous[threads[idx].Block.IDV7]...)
		}
	}
	return nil
}

// threadBlock is the block a new thread is on: the one sent, or the block
// that replaced it when a save did. A block thread needs a block the page
// holds (ErrNoSuchBlock); a text thread keeps an unknown block as sent.
func (i *Instance) threadBlock(
	ctx context.Context,
	q repository.TXQuerier,
	params CreateThreadParams,
) (types.NullIDV7, error) {
	if !params.Block.Valid {
		return params.Block, nil
	}
	latest, err := i.latestMarks(ctx, q, params.Document)
	if err != nil {
		return types.NullIDV7{}, err
	}
	if slices.Contains(latest.blocks, params.Block.IDV7) {
		return params.Block, nil
	}
	if len(latest.blocks) > 0 {
		rows, errFollow := q.SelectBlockSuccessors(ctx, &repository.SelectBlockSuccessorsParams{
			Stale: []types.IDV7{params.Block.IDV7}, Current: latest.blocks,
		})
		if errFollow != nil {
			i.logger.Warn("failed to follow a thread block", zap.Error(errFollow))
			return types.NullIDV7{}, db.Error(errFollow)
		}
		if len(rows) > 0 {
			return types.NewNullIDV7FromIDV7(&rows[0].Current), nil
		}
	}
	if params.Quote == nil {
		return types.NullIDV7{}, ErrNoSuchBlock
	}
	return params.Block, nil
}

// moveThreads moves a page's threads to the blocks that replaced theirs on
// a save, telling the workspace when some moved.
func (i *Instance) moveThreads(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	doc *repository.Document,
	moves map[string]string,
) error {
	if len(moves) == 0 || doc.Profile != repository.DocumentProfilePage {
		return nil
	}
	payload, err := json.Marshal(moves)
	if err != nil {
		return fmt.Errorf("failed to encode block moves: %w", err)
	}
	moved, err := q.MoveThreadBlocks(ctx, &repository.MoveThreadBlocksParams{Document: doc.ID, Moves: payload})
	if err != nil {
		i.logger.Warn("failed to move threads to their blocks", zap.Error(err))
		return db.Error(err)
	}
	if moved == 0 {
		return nil
	}
	return i.live(ctx, tx, doc.Workspace, EventCommentsChanged, documentEvent(doc.ID))
}

// walkCommentMarks adds the threads the comment marks of a node and what it
// holds name.
func walkCommentMarks(node map[string]any, out *[]types.IDV7) {
	marks, _ := node["marks"].([]any)
	for _, raw := range marks {
		mark, _ := raw.(map[string]any)
		if typ, _ := mark["type"].(string); typ != markComment {
			continue
		}
		attrs, _ := mark["attrs"].(map[string]any)
		s, _ := attrs["thread"].(string)
		if id, err := types.NewIDV7(s); err == nil && !slices.Contains(*out, id) {
			*out = append(*out, id)
		}
	}
	children, _ := node["content"].([]any)
	for _, raw := range children {
		if child, ok := raw.(map[string]any); ok {
			walkCommentMarks(child, out)
		}
	}
}

func threadFromDB(r *repository.DocumentsThread) Thread {
	anchor := AnchorPage
	switch {
	case r.DetachedAt.Valid:
		// Detached from the text or block an edit replaced: on the page,
		// its quote kept (see [Instance.UpdatePage]).
	case r.Quote.Valid:
		anchor = AnchorText
	case r.Block.Valid:
		anchor = AnchorBlock
	}
	return Thread{
		ID: r.ID, Document: r.Document, Task: r.Task, Anchor: anchor, Block: r.Block, Quote: db.ToStringPTR(r.Quote),
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, ResolvedAt: db.ToTimePTR(r.ResolvedAt),
		ResolvedBy: r.ResolvedBy, StatusChange: statusChangeFromDB(r), Comments: []Comment{},
	}
}

func commentFromDB(r *repository.DocumentsComment) Comment {
	return Comment{
		ID: r.ID, Thread: r.Thread, Body: r.Body, Author: r.Author, CreatedAt: r.CreatedAt,
		EditedAt: db.ToTimePTR(r.EditedAt), DeletedAt: db.ToTimePTR(r.DeletedAt),
	}
}

// mentioningBefore reads the body of a comment before an edit, when the
// new body mentions members: the members it mentioned already are not
// asked again. Nil otherwise.
func (i *Instance) mentioningBefore(
	ctx context.Context,
	q repository.TXQuerier,
	c Comment,
	body []NewBlock,
) ([]Block, error) {
	if len(bodyMentions(body).members) == 0 {
		return nil, nil
	}
	latest, err := q.SelectMaxDocumentVersion(ctx, c.Body)
	if err != nil {
		i.logger.Warn("failed to read the latest version of a comment", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.loadPreviousVersionBlocks(ctx, q, c.Body, latest)
}
