package documents

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// LabelCategories are the label categories of a workspace's pages with
// their values, by priority then name, values by position.
func (i *Instance) LabelCategories(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) ([]labels.Category, error) {
	return i.labels.Categories(ctx, labels.PagesScope(workspace), tx...)
}

// LabelCounts are the label counts of the pages of a workspace a viewer
// sees (not trashed), for facets; nil viewer counts them all.
func (i *Instance) LabelCounts(ctx context.Context, workspace types.IDV7, viewer *Viewer) (labels.Counts, error) {
	filter := &repository.SelectDocumentsParams{Workspace: workspace, AllVisible: viewer == nil}
	if viewer != nil {
		if err := i.newAccess(workspace, *viewer).listFilter(ctx, filter); err != nil {
			return labels.Counts{}, err
		}
	}
	rows, err := i.db.Read().GetRepository().CountDocumentsLabels(ctx, &repository.CountDocumentsLabelsParams{
		Workspace: workspace, AllVisible: filter.AllVisible, VisibleFolders: filter.VisibleFolders,
		Viewer: filter.Viewer, ViewerGroups: filter.ViewerGroups, ViewerProjects: filter.ViewerProjects,
		ViewerAdminProjects: filter.ViewerAdminProjects, ViewerChats: filter.ViewerChats,
	})
	if err != nil {
		i.logger.Warn("failed to count pages labels", zap.Error(err))
		return labels.Counts{}, db.Error(err)
	}
	out := labels.NewCounts()
	for _, r := range rows {
		out.Add(r.Kind, r.ID, r.Items)
	}
	return out, nil
}

// CreateLabelCategory creates a label category of a workspace's pages. See
// [labels.Instance.CreateCategory].
//
// Emits a `labels.changed` live event.
func (i *Instance) CreateLabelCategory(
	ctx context.Context,
	workspace types.IDV7,
	params labels.CategoryParams,
	tx ...pgx.Tx,
) (labels.Category, error) {
	return withLabelsChanged(ctx, i, workspace, tx, func(tx pgx.Tx) (labels.Category, error) {
		return i.labels.CreateCategory(ctx, labels.PagesScope(workspace), params, tx)
	})
}

// UpdateLabelCategory updates a label category of a workspace's pages.
// See [labels.Instance.UpdateCategory].
//
// Emits a `labels.changed` live event.
func (i *Instance) UpdateLabelCategory(
	ctx context.Context,
	workspace, id types.IDV7,
	update labels.CategoryUpdate,
	tx ...pgx.Tx,
) (labels.Category, error) {
	return withLabelsChanged(ctx, i, workspace, tx, func(tx pgx.Tx) (labels.Category, error) {
		return i.labels.UpdateCategory(ctx, labels.PagesScope(workspace), id, update, tx)
	})
}

// DeleteLabelCategory deletes a label category of a workspace's pages:
// its pages lose its values.
//
// Emits a `labels.changed` live event.
func (i *Instance) DeleteLabelCategory(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) error {
	_, err := withLabelsChanged(ctx, i, workspace, tx, func(tx pgx.Tx) (struct{}, error) {
		return struct{}{}, i.labels.DeleteCategory(ctx, labels.PagesScope(workspace), id, tx)
	})
	return err
}

// CreateLabelValue adds a value last in a label category of a workspace's
// pages. See [labels.Instance.CreateValue].
//
// Emits a `labels.changed` live event.
func (i *Instance) CreateLabelValue(
	ctx context.Context,
	workspace, category types.IDV7,
	params labels.ValueParams,
	tx ...pgx.Tx,
) (labels.Value, error) {
	return withLabelsChanged(ctx, i, workspace, tx, func(tx pgx.Tx) (labels.Value, error) {
		return i.labels.CreateValue(ctx, labels.PagesScope(workspace), category, params, tx)
	})
}

// UpdateLabelValue updates, or moves, a label value of a workspace's
// pages. See [labels.Instance.UpdateValue].
//
// Emits a `labels.changed` live event.
func (i *Instance) UpdateLabelValue(
	ctx context.Context,
	workspace, id types.IDV7,
	update labels.ValueUpdate,
	tx ...pgx.Tx,
) (labels.Value, error) {
	return withLabelsChanged(ctx, i, workspace, tx, func(tx pgx.Tx) (labels.Value, error) {
		return i.labels.UpdateValue(ctx, labels.PagesScope(workspace), id, update, tx)
	})
}

// DeleteLabelValue deletes a label value of a workspace's pages: its pages
// lose it.
//
// Emits a `labels.changed` live event.
func (i *Instance) DeleteLabelValue(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) error {
	_, err := withLabelsChanged(ctx, i, workspace, tx, func(tx pgx.Tx) (struct{}, error) {
		return struct{}{}, i.labels.DeleteValue(ctx, labels.PagesScope(workspace), id, tx)
	})
	return err
}

// withLabelsChanged runs a change of a workspace's page labels in a
// transaction and publishes [EventLabelsChanged] with it.
func withLabelsChanged[T any](
	ctx context.Context,
	i *Instance,
	workspace types.IDV7,
	tx []pgx.Tx,
	change func(tx pgx.Tx) (T, error),
) (T, error) {
	var out T
	err := i.write(ctx, tx, func(_ repository.TXQuerier, tx pgx.Tx) error {
		var err error
		if out, err = change(tx); err != nil {
			return err
		}
		return i.live(ctx, tx, workspace, EventLabelsChanged, LiveEvent{})
	})
	return out, err
}

// filterJSON is a label filter as the queries take it; nil for none.
func filterJSON(f *labels.Filter) ([]byte, error) {
	if f == nil {
		return nil, nil
	}
	return json.Marshal(f)
}
