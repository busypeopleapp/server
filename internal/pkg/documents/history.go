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
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// NotificationApproval is the kind of the notification of a decision on a
// page version; its data is the page, the version and the decision.
const NotificationApproval = "document.approval"

// MaxApprovalNote is the longest note of an approval, in characters.
const MaxApprovalNote = 1000

var (
	// ErrNoSuchBlock is returned when no version of the document holds a
	// block.
	ErrNoSuchBlock = errors.New("no such block")
	// ErrNotLatestVersion is returned when a decision is not on the
	// latest version of a page.
	ErrNotLatestVersion = errors.New("only the latest version can be approved")
	// ErrInvalidDecision is returned for a decision out of the list, or too
	// long a note.
	ErrInvalidDecision = errors.New("invalid approval")
)

// Decision is a decision on a page version.
type Decision = repository.DocumentApprovalDecision

// BlockRevision is a state of a block: the row holding it.
type BlockRevision struct {
	ID        types.IDV7
	BlockType BlockType
	Content   json.RawMessage
	Markdown  *string
	CreatedBy types.NullIDV7
	// ViaApp is the AI app the revision was written with; nil for a
	// member in BusyPeople.
	ViaApp    *viaapp.Mark
	CreatedAt time.Time
}

// Approval is a decision on a page version, of a member or of someone from
// outside the workspace.
type Approval struct {
	Document types.IDV7
	Version  int32
	// User is the member who decided; zero for a guest.
	User types.IDV7
	// Guest is who decided from outside the workspace; nil for a member.
	Guest     *ApprovalGuest
	Decision  Decision
	Note      *string
	CreatedAt time.Time
}

// ApprovalGuest is someone from outside the workspace who decided on a page
// version, named as they were then.
type ApprovalGuest struct {
	ID    types.IDV7
	Name  string
	Email string
}

// ApproveParams carries a member's decision on a page version.
type ApproveParams struct {
	Workspace types.IDV7
	Document  types.IDV7
	Version   int32
	User      types.IDV7
	Decision  Decision
	Note      *string
}

// approvalData is the data of an approval notification.
type approvalData struct {
	Document types.IDV7 `json:"document"`
	Version  int32      `json:"version"`
	Decision Decision   `json:"decision"`
	// Guest is who decided from outside the workspace: the notification
	// has no actor then.
	Guest *approvalGuestData `json:"guest,omitempty"`
}

// approvalGuestData names a guest in an approval notification.
type approvalGuestData struct {
	ID   types.IDV7 `json:"id"`
	Name string     `json:"name"`
}

// BlockHistory returns a block of a document and the states it replaced,
// newest first (100 at most): who changed it and when, and its content.
func (i *Instance) BlockHistory(ctx context.Context, document, block types.IDV7) ([]BlockRevision, error) {
	rows, err := i.db.Read().GetRepository().SelectBlockHistory(ctx, &repository.SelectBlockHistoryParams{
		Block: block, Document: document,
	})
	if err != nil {
		i.logger.Warn("failed to read a block's history", zap.Error(err))
		return nil, db.Error(err)
	}
	if len(rows) == 0 {
		return nil, ErrNoSuchBlock
	}
	return slicesteroid.Map(rows, func(r *repository.SelectBlockHistoryRow) BlockRevision {
		return BlockRevision{
			ID: r.ID, BlockType: r.BlockType, Content: r.Content, Markdown: pgTextToPtr(r.TextContent),
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, ViaApp: viaapp.FromColumns(r.ViaApp, r.ViaAppName),
		}
	}), nil
}

// RestoreVersion saves the content of an earlier version of a document as
// its new version. The blocks still in the latest version keep their
// identity; the others come back as new blocks.
func (i *Instance) RestoreVersion(
	ctx context.Context,
	document, version types.IDV7,
	actor *types.IDV7,
) (Version, error) {
	v, err := i.GetVersion(ctx, version)
	if err != nil {
		return Version{}, err
	}
	if v.Document != document {
		return Version{}, ErrNoSuchVersion
	}
	old, err := i.GetVersionBlocks(ctx, version)
	if err != nil {
		return Version{}, err
	}
	q := i.db.Read().GetRepository()
	latest, err := q.SelectMaxDocumentVersion(ctx, document)
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return Version{}, db.Error(err)
	}
	current, err := i.loadPreviousVersionBlocks(ctx, q, document, latest)
	if err != nil {
		return Version{}, err
	}
	blocks := make([]NewBlock, 0, len(old))
	for _, b := range old {
		nb := NewBlock{BlockType: b.BlockType, Content: b.Content}
		if slices.ContainsFunc(current, func(c Block) bool { return c.ID == b.ID }) {
			nb.ID = types.NewNullIDV7FromIDV7(&b.ID)
		} else if nb.Content, err = withoutBlockID(b.Content); err != nil {
			return Version{}, err
		}
		blocks = append(blocks, nb)
	}
	return i.CreateVersion(ctx, CreateVersionParams{Document: document, Blocks: blocks, Actor: actor, copied: true})
}

// Approvals lists the decisions on a version of a page, the first first:
// the members' and the guests'.
func (i *Instance) Approvals(ctx context.Context, document types.IDV7, version int32) ([]Approval, error) {
	rows, err := i.db.Read().GetRepository().SelectApprovals(ctx, &repository.SelectApprovalsParams{
		Document: document, Version: version,
	})
	if err != nil {
		i.logger.Warn("failed to list approvals", zap.Error(err))
		return nil, db.Error(err)
	}
	out := slicesteroid.Map(rows, approvalFromDB)
	guests, err := i.guestApprovals(ctx, i.db.Read().GetRepository(), document, version, nil)
	if err != nil {
		return nil, err
	}
	out = append(out, guests...)
	slices.SortStableFunc(out, func(a, b Approval) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// Approve records a member's decision on the latest version of a page,
// replacing theirs, and notifies the page's owners.
func (i *Instance) Approve(ctx context.Context, params ApproveParams) (Approval, error) {
	if !params.Decision.Valid() || (params.Note != nil && len([]rune(*params.Note)) > MaxApprovalNote) {
		return Approval{}, ErrInvalidDecision
	}
	var out Approval
	err := i.write(ctx, nil, func(q repository.TXQuerier, tx pgx.Tx) error {
		if _, err := i.changeablePage(ctx, q, params.Workspace, params.Document); err != nil {
			return err
		}
		latest, err := q.SelectMaxDocumentVersion(ctx, params.Document)
		if err != nil {
			i.logger.Warn("failed to read the latest document version", zap.Error(err))
			return db.Error(err)
		}
		if params.Version != latest {
			return ErrNotLatestVersion
		}
		row, err := q.UpsertApproval(ctx, &repository.UpsertApprovalParams{
			Document: params.Document, Version: params.Version, User: params.User, Decision: params.Decision,
			Note: db.FromStringPTR(params.Note),
		})
		if err != nil {
			i.logger.Warn("failed to record an approval", zap.Error(err))
			return db.Error(err)
		}
		out = approvalFromDB(row)
		if err = i.notifyApproval(ctx, q, tx, params.Workspace, out); err != nil {
			return err
		}
		if err = i.pageApproved(ctx, tx, params.Workspace, out); err != nil {
			return err
		}
		return i.live(ctx, tx, params.Workspace, EventApprovalsChanged, documentEvent(params.Document))
	})
	return out, err
}

// DescribeApproval reads an approval notification in an email.
func (i *Instance) DescribeApproval(
	ctx context.Context,
	tx pgx.Tx,
	n notifications.Notification,
	actor string,
	l i18n.Locale,
) (notifications.EmailLine, bool) {
	var data approvalData
	if err := json.Unmarshal(n.Data, &data); err != nil {
		return notifications.EmailLine{}, false
	}
	d, err := i.Get(ctx, data.Document, tx)
	if err != nil {
		return notifications.EmailLine{}, false
	}
	if data.Guest != nil {
		actor = data.Guest.Name
	}
	if data.Decision == repository.DocumentApprovalDecisionApproved {
		return documentLine(l, mailing.ItemReview, d.Name, l.Get("%s approved %s", actor, d.Name)), true
	}
	return documentLine(l, mailing.ItemReview, d.Name, l.Get("%s asked for changes to %s", actor, d.Name)), true
}

// notifyApproval notifies the owners of a page of a decision on it, but
// its author.
func (i *Instance) notifyApproval(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	workspace types.IDV7,
	a Approval,
) error {
	owners, err := q.SelectDocumentOwners(ctx, a.Document)
	if err != nil {
		i.logger.Warn("failed to read page owners", zap.Error(err))
		return db.Error(err)
	}
	content := approvalData{Document: a.Document, Version: a.Version, Decision: a.Decision}
	author, actor := a.User, &a.User
	if a.Guest != nil {
		content.Guest = &approvalGuestData{ID: a.Guest.ID, Name: a.Guest.Name}
		author, actor = a.Guest.ID, nil
	}
	owners = slices.DeleteFunc(owners, func(u types.IDV7) bool { return actor != nil && u == *actor })
	if len(owners) == 0 {
		return nil
	}
	data, err := json.Marshal(content)
	if err != nil {
		return fmt.Errorf("failed to encode an approval: %w", err)
	}
	if _, err = i.notifications.Notify(ctx, tx, notifications.NotifyParams{
		Workspace: workspace, Users: owners, Kind: NotificationApproval, Data: data,
		Key:   fmt.Sprintf("%s:%s:%d:%s", NotificationApproval, a.Document, a.Version, author),
		Actor: actor,
		// A changed decision refreshes the owners' notification.
		Refresh: true,
	}); err != nil {
		return fmt.Errorf("failed to notify an approval: %w", err)
	}
	return nil
}

// recordLineage links the blocks a version changed to the rows they
// replaced.
func (i *Instance) recordLineage(ctx context.Context, q repository.TXQuerier, moves map[string]string) error {
	if len(moves) == 0 {
		return nil
	}
	payload, err := json.Marshal(moves)
	if err != nil {
		return fmt.Errorf("failed to encode block lineage: %w", err)
	}
	if err = q.InsertBlockLineage(ctx, payload); err != nil {
		i.logger.Warn("failed to record block lineage", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// blockMoves maps the blocks a version changed (new rows) to the rows of
// the previous version they replace.
func blockMoves(incoming, resolved []NewBlock, previous []Block) map[string]string {
	moves := map[string]string{}
	for idx, b := range incoming {
		if idx >= len(resolved) || !b.ID.Valid || !resolved[idx].ID.Valid || b.ID == resolved[idx].ID {
			continue
		}
		if slices.ContainsFunc(previous, func(p Block) bool { return p.ID == b.ID.IDV7 }) {
			moves[resolved[idx].ID.IDV7.String()] = b.ID.IDV7.String()
		}
	}
	return moves
}

// withoutBlockID returns a block's content without its block id.
func withoutBlockID(content []byte) ([]byte, error) {
	node, err := decodeNode(content)
	if err != nil {
		return content, nil //nolint:nilerr // Not a node: kept as is.
	}
	if attrs, ok := node["attrs"].(map[string]any); ok {
		delete(attrs, BlockIDAttr)
	}
	out, err := json.Marshal(node)
	if err != nil {
		return nil, fmt.Errorf("failed to encode a block: %w", err)
	}
	return out, nil
}

func approvalFromDB(r *repository.DocumentsApproval) Approval {
	return Approval{
		Document: r.Document, Version: r.Version, User: r.User, Decision: r.Decision, Note: db.ToStringPTR(r.Note),
		CreatedAt: r.CreatedAt,
	}
}

// LatestVersionNumber returns the number of a document's latest version;
// 0 without one.
func (i *Instance) LatestVersionNumber(ctx context.Context, id types.IDV7) (int32, error) {
	n, err := i.db.Read().GetRepository().SelectMaxDocumentVersion(ctx, id)
	if err != nil {
		i.logger.Warn("failed to read the latest document version", zap.Error(err))
		return 0, db.Error(err)
	}
	return n, nil
}
