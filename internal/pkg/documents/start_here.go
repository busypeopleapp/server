package documents

import (
	"context"
	"errors"
	"slices"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// MaxStartHere is how many pages a workspace pins for newcomers.
const MaxStartHere = 50

var (
	// ErrTooManyStartHere is returned when pinning past [MaxStartHere].
	ErrTooManyStartHere = errors.New("too many start here pages")
	// ErrNotPage is returned when pinning a document that is not a page (a
	// description, a comment).
	ErrNotPage = errors.New("not a page")
	// ErrInvalidStartHereOrder is returned for an order that lists a page
	// not pinned, or a page twice.
	ErrInvalidStartHereOrder = errors.New("invalid start here order")
)

// StartHerePage is a page pinned for newcomers, with its labels.
type StartHerePage struct {
	Document

	Labels []labels.Label
}

// PinStartHere pins a page of a workspace for newcomers, last; a page
// pinned already stays where it is. ErrNoSuchDocument for a page of
// another workspace or trashed, ErrNotPage for a description or a comment,
// ErrTooManyStartHere past [MaxStartHere]. Workspace admins only: the
// caller checks.
func (i *Instance) PinStartHere(ctx context.Context, workspace, document, actor types.IDV7) error {
	q := i.db.Write().GetRepository()
	row, err := q.SelectDocumentByID(ctx, document)
	if db.IsErrNotFound(err) {
		return ErrNoSuchDocument
	}
	if err != nil {
		i.logger.Warn("failed to read a page to pin", zap.Error(err))
		return db.Error(err)
	}
	d := documentFromDB(row)
	if d.Workspace != workspace || d.TrashedAt != nil {
		return ErrNoSuchDocument
	}
	if !d.IsPage() {
		return ErrNotPage
	}
	pinned, err := q.PinStartHere(ctx, &repository.PinStartHereParams{
		Workspace: workspace, Document: document, PinnedBy: types.NewNullIDV7FromIDV7(&actor), Max: MaxStartHere,
	})
	if err != nil {
		i.logger.Warn("failed to pin a page", zap.Error(err))
		return db.Error(err)
	}
	if !pinned.Bool {
		return ErrTooManyStartHere
	}
	return nil
}

// UnpinStartHere unpins a page of a workspace; nothing when it is not.
func (i *Instance) UnpinStartHere(ctx context.Context, workspace, document types.IDV7) error {
	if err := i.db.Write().GetRepository().UnpinStartHere(ctx, &repository.UnpinStartHereParams{
		Workspace: workspace, Document: document,
	}); err != nil {
		i.logger.Warn("failed to unpin a page", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// OrderStartHere orders the pinned pages of a workspace: `documents` come
// first in this order, the others keep their order after them. Each must
// be pinned, trashed or not, and given once (ErrInvalidStartHereOrder
// otherwise).
func (i *Instance) OrderStartHere(ctx context.Context, workspace types.IDV7, documents []types.IDV7) error {
	q := i.db.Write().GetRepository()
	pinned, err := q.SelectStartHereIDs(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list pinned pages", zap.Error(err))
		return db.Error(err)
	}
	order, err := startHereOrder(pinned, documents)
	if err != nil {
		return err
	}
	if err = q.SetStartHereOrder(ctx, &repository.SetStartHereOrderParams{
		Workspace: workspace, Documents: order,
	}); err != nil {
		i.logger.Warn("failed to order pinned pages", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// StartHere lists the pages pinned in a workspace that the viewer can open,
// not trashed, by position, with their labels: three queries besides the
// viewer's access.
func (i *Instance) StartHere(ctx context.Context, workspace types.IDV7, viewer Viewer) ([]StartHerePage, error) {
	filter, err := i.PageFilter(ctx, workspace, viewer)
	if err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectStartHere(ctx, &repository.SelectStartHereParams{
		Workspace: workspace, Viewer: filter.Viewer, AllVisible: filter.AllVisible,
		VisibleFolders: filter.VisibleFolders, ViewerGroups: filter.ViewerGroups,
		ViewerProjects: filter.ViewerProjects, ViewerAdminProjects: filter.ViewerAdminProjects,
		ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to list pinned pages", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.startHerePages(ctx, rows)
}

// StartHereAll lists every page pinned in a workspace, trashed or not, by
// position, with their labels, for its admins to manage the list.
func (i *Instance) StartHereAll(ctx context.Context, workspace types.IDV7) ([]StartHerePage, error) {
	rows, err := i.db.Read().GetRepository().SelectStartHereAll(ctx, workspace)
	if err != nil {
		i.logger.Warn("failed to list every pinned page", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.startHerePages(ctx, rows)
}

// startHerePages are the pages of these rows, with their labels.
func (i *Instance) startHerePages(ctx context.Context, rows []*repository.Document) ([]StartHerePage, error) {
	out := make([]StartHerePage, 0, len(rows))
	for _, r := range rows {
		out = append(out, StartHerePage{Document: documentFromDB(r)})
	}
	if err := i.withLabels(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// withLabels sets the labels of the pages, in one query.
func (i *Instance) withLabels(ctx context.Context, pages []StartHerePage) error {
	if len(pages) == 0 {
		return nil
	}
	ids := make([]types.IDV7, 0, len(pages))
	for _, p := range pages {
		ids = append(ids, p.ID)
	}
	byPage, err := i.labels.DocumentsLabels(ctx, ids)
	if err != nil {
		return err
	}
	for k := range pages {
		pages[k].Labels = byPage[pages[k].ID]
		if pages[k].Labels == nil {
			pages[k].Labels = []labels.Label{}
		}
	}
	return nil
}

// startHereOrder is the new order of the pinned pages: those given first,
// then the others in their order. ErrInvalidStartHereOrder for a page not
// pinned or given twice.
func startHereOrder(pinned, given []types.IDV7) ([]types.IDV7, error) {
	seen := make(map[types.IDV7]bool, len(given))
	for _, id := range given {
		if seen[id] || !slices.Contains(pinned, id) {
			return nil, ErrInvalidStartHereOrder
		}
		seen[id] = true
	}
	order := slices.Clone(given)
	for _, id := range pinned {
		if !seen[id] {
			order = append(order, id)
		}
	}
	return order, nil
}
