package documents

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// ReferenceKind is what a document references.
type ReferenceKind string

const (
	// ReferenceMember is a member, mentioned.
	ReferenceMember ReferenceKind = "member"
	// ReferenceGroup is a group, mentioned.
	ReferenceGroup ReferenceKind = "group"
	// ReferencePage is a page, mentioned or linked as a block.
	ReferencePage ReferenceKind = "page"
	// ReferenceTask is a task: mentioned, a widget's target, or a to-do's.
	ReferenceTask ReferenceKind = "task"
	// ReferenceProject is a project, mentioned or a widget's target.
	ReferenceProject ReferenceKind = "project"
	// ReferenceMessage is a quoted chat message.
	ReferenceMessage ReferenceKind = "message"
	// ReferenceEvent is a calendar event, as a card.
	ReferenceEvent ReferenceKind = "event"
)

// References are what a version references, by kind, each target once.
type References map[ReferenceKind][]types.IDV7

// CollectReferences returns what blocks reference, at any depth: mentions
// (their kind), page links, quoted messages, event cards, widget targets
// (a project or a task, after their kind) and the tasks of to-dos. Files
// are tracked apart, with the blocks (`documents_blocks_files`).
func CollectReferences(blocks []NewBlock) References {
	refs := make(References)
	for _, b := range blocks {
		node, err := decodeNode(b.Content)
		if err != nil {
			continue
		}
		refs.collect(node)
	}
	return refs
}

// ReferencingParams carries what [Instance.ReferencingDocuments] lists.
type ReferencingParams struct {
	Workspace types.IDV7
	Kind      ReferenceKind
	Target    types.IDV7
	Limit     int32
	Offset    int32
}

// ReferencingDocuments lists the documents, not trashed, whose latest
// version references a target, by name, with their total. Callers filter
// what their reader may see.
func (i *Instance) ReferencingDocuments(
	ctx context.Context,
	params ReferencingParams,
	tx ...pgx.Tx,
) ([]Document, int64, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectReferencingDocuments(ctx,
		&repository.SelectReferencingDocumentsParams{
			Workspace: params.Workspace,
			Kind:      repository.DocumentsReferenceKind(params.Kind),
			Target:    params.Target,
			Limit:     params.Limit,
			Offset:    params.Offset,
		})
	if err != nil {
		i.logger.Warn("failed to list referencing documents", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	return slicesteroid.Map(rows, func(r *repository.SelectReferencingDocumentsRow) Document {
		return documentFromDB(&repository.Document{
			ID: r.ID, Project: r.Project, Name: r.Name, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt, ArchivedAt: r.ArchivedAt, Workspace: r.Workspace, Profile: r.Profile,
			Folder: r.Folder, Rank: r.Rank, Restricted: r.Restricted, TrashedAt: r.TrashedAt, TrashedBy: r.TrashedBy,
			CreatedViaApp: r.CreatedViaApp, CreatedViaAppName: r.CreatedViaAppName,
			UpdatedViaApp: r.UpdatedViaApp, UpdatedViaAppName: r.UpdatedViaAppName,
		})
	}), total, nil
}

// storeReferences replaces what a document references.
func (i *Instance) storeReferences(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, document types.IDV7,
	refs References,
) error {
	if err := q.DeleteDocumentReferences(ctx, document); err != nil {
		i.logger.Warn("failed to drop document references", zap.Error(err))
		return db.Error(err)
	}
	kinds := make([]ReferenceKind, 0, len(refs))
	for kind := range refs {
		kinds = append(kinds, kind)
	}
	slices.SortFunc(kinds, func(a, b ReferenceKind) int { return strings.Compare(string(a), string(b)) })
	for _, kind := range kinds {
		if err := q.InsertDocumentReferences(ctx, &repository.InsertDocumentReferencesParams{
			Workspace: workspace,
			Document:  document,
			Kind:      repository.DocumentsReferenceKind(kind),
			Targets:   refs[kind],
		}); err != nil {
			i.logger.Warn("failed to record document references", zap.Error(err))
			return db.Error(err)
		}
	}
	return nil
}

// collect adds what a node and the nodes it holds reference.
func (r References) collect(node map[string]any) {
	attrs, _ := node["attrs"].(map[string]any)
	typ, _ := node["type"].(string)
	switch typ {
	case nodeMention:
		kind, _ := attrs[keyKind].(string)
		r.add(ReferenceKind(kind), attrs["id"])
	case nodePageLink:
		r.add(ReferencePage, attrs["document"])
	case nodeMessageQuote:
		r.add(ReferenceMessage, attrs["message"])
	case nodeEventCard:
		r.add(ReferenceEvent, attrs["event"])
	case nodeWidget:
		kind, _ := attrs[keyKind].(string)
		scheme, _, _ := strings.Cut(kind, ".")
		r.add(ReferenceKind(scheme), attrs["target"])
	case nodeTaskItem:
		r.add(ReferenceTask, attrs["task"])
	}
	children, _ := node["content"].([]any)
	for _, raw := range children {
		if child, ok := raw.(map[string]any); ok {
			r.collect(child)
		}
	}
}

// add adds a target of a kind, once.
func (r References) add(kind ReferenceKind, value any) {
	s, _ := value.(string)
	id, err := types.NewIDV7(s)
	if err != nil || !repository.DocumentsReferenceKind(kind).Valid() || slices.Contains(r[kind], id) {
		return
	}
	r[kind] = append(r[kind], id)
}
