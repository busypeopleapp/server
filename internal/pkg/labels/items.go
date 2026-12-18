package labels

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// TasksLabels are the labels of tasks, by task; each task's by category
// priority, then value position. Tasks without labels are left out.
func (i *Instance) TasksLabels(ctx context.Context, tasks []types.IDV7, tx ...pgx.Tx) (map[types.IDV7][]Label, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectTasksLabels(ctx, tasks)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read tasks labels")
		return nil, db.Error(err)
	}
	out := map[types.IDV7][]Label{}
	for _, r := range rows {
		out[r.Task] = append(out[r.Task], Label{Category: r.Category, Value: r.Value})
	}
	return out, nil
}

// DocumentsLabels are the labels of pages, as [Instance.TasksLabels].
func (i *Instance) DocumentsLabels(
	ctx context.Context,
	documents []types.IDV7,
	tx ...pgx.Tx,
) (map[types.IDV7][]Label, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectDocumentsLabels(ctx, documents)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read pages labels")
		return nil, db.Error(err)
	}
	out := map[types.IDV7][]Label{}
	for _, r := range rows {
		out[r.Document] = append(out[r.Document], Label{Category: r.Category, Value: r.Value})
	}
	return out, nil
}

// SetTaskLabels replaces the labels of a task with values of the scope
// (its project's, its group's included). See [Instance.SetDocumentLabels] for the checks.
func (i *Instance) SetTaskLabels(
	ctx context.Context,
	scope Scope,
	task types.IDV7,
	values []types.IDV7,
	tx ...pgx.Tx,
) ([]Label, error) {
	return i.set(ctx, scope, values, tx, func(q repository.TXQuerier, labels []Label) error {
		if err := q.DeleteTaskLabels(ctx, task); err != nil {
			return err
		}
		keys, vals := split(labels)
		return q.InsertTaskLabels(ctx, &repository.InsertTaskLabelsParams{Task: task, Keys: keys, Vals: vals})
	})
}

// SetDocumentLabels replaces the labels of a page with values of the
// scope (its workspace's). Values that are not of the scope are
// [ErrNoSuchValue]; two values of a single-value category
// [ErrSingleValue]; more than [MaxItemLabels] [ErrTooManyLabels].
// Repeated values count once. It returns the labels, by category priority
// then value position.
func (i *Instance) SetDocumentLabels(
	ctx context.Context,
	scope Scope,
	document types.IDV7,
	values []types.IDV7,
	tx ...pgx.Tx,
) ([]Label, error) {
	return i.set(ctx, scope, values, tx, func(q repository.TXQuerier, labels []Label) error {
		if err := q.DeleteDocumentLabels(ctx, document); err != nil {
			return err
		}
		keys, vals := split(labels)
		return q.InsertDocumentLabels(ctx, &repository.InsertDocumentLabelsParams{
			Document: document,
			Keys:     keys,
			Vals:     vals,
		})
	})
}

// Labels are values of categories as labels, in the categories' order
// (priority, then value position). Values of no category are
// [ErrNoSuchValue]; two values of a single-value category
// [ErrSingleValue].
func Labels(categories []Category, values []types.IDV7) ([]Label, error) {
	values = slices.Compact(slices.SortedFunc(slices.Values(values), compareIDs))
	var out []Label
	found := 0
	for _, c := range categories {
		set := 0
		for _, v := range c.Values {
			if !slices.Contains(values, v.ID) {
				continue
			}
			set++
			found++
			if set > 1 && !c.Multiple {
				return nil, ErrSingleValue
			}
			out = append(out, Label{Category: c.ID, Value: v.ID})
		}
	}
	if found != len(values) {
		return nil, ErrNoSuchValue
	}
	return out, nil
}

// ProjectCounts are the label counts of a project's tasks that are not
// archived, over its categories and its group's.
func (i *Instance) ProjectCounts(ctx context.Context, project types.IDV7, tx ...pgx.Tx) (Counts, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).CountProjectTasksLabels(ctx, project)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count tasks labels")
		return Counts{}, db.Error(err)
	}
	out := NewCounts()
	for _, r := range rows {
		out.Add(r.Kind, r.ID, r.Items)
	}
	return out, nil
}

// GroupCounts are the label counts of a group's categories over the
// tasks, not archived, of some of its projects (those a reader sees).
func (i *Instance) GroupCounts(
	ctx context.Context,
	group types.IDV7,
	projects []types.IDV7,
	tx ...pgx.Tx,
) (Counts, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).CountProjectGroupTasksLabels(
		ctx,
		&repository.CountProjectGroupTasksLabelsParams{Projects: projects, ProjectGroup: group},
	)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count tasks labels")
		return Counts{}, db.Error(err)
	}
	out := NewCounts()
	for _, r := range rows {
		out.Add(r.Kind, r.ID, r.Items)
	}
	return out, nil
}

// set checks values against the scope and writes them with write.
func (i *Instance) set(
	ctx context.Context,
	scope Scope,
	values []types.IDV7,
	tx []pgx.Tx,
	write func(q repository.TXQuerier, labels []Label) error,
) ([]Label, error) {
	values = slices.Compact(slices.SortedFunc(slices.Values(values), compareIDs))
	if len(values) > MaxItemLabels {
		return nil, ErrTooManyLabels
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	categories, err := i.Categories(ctx, scope, tx...)
	if err != nil {
		return nil, err
	}
	labels, err := Labels(categories, values)
	if err != nil {
		return nil, err
	}
	err = write(repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...), labels)
	if db.IsUniqueViolationOn(err, constraintSingleValue) {
		return nil, ErrSingleValue
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to write labels")
		return nil, db.Error(err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	return labels, nil
}

// split is the categories and values of labels.
func split(labels []Label) ([]types.IDV7, []types.IDV7) {
	keys := make([]types.IDV7, 0, len(labels))
	vals := make([]types.IDV7, 0, len(labels))
	for _, l := range labels {
		keys = append(keys, l.Category)
		vals = append(vals, l.Value)
	}
	return keys, vals
}

// compareIDs orders ids.
func compareIDs(a, b types.IDV7) int {
	return slices.Compare(a.ID[:], b.ID[:])
}
