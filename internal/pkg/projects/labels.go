package projects

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// activityDetailLabels is the activity detail recorded when a task's
// labels change.
const activityDetailLabels = "labels"

// LabelCategories are the label categories of a project, its group's
// included (see [labels.Category.Scope]), with their values, by priority
// then name, values by position.
func (i *Instance) LabelCategories(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]labels.Category, error) {
	return i.labels.Categories(ctx, labels.ProjectScope(project), tx...)
}

// LabelCounts are the label counts of a project's tasks that are not
// archived, for facets, over its categories and its group's.
func (i *Instance) LabelCounts(ctx context.Context, project types.IDV7, tx ...pgx.Tx) (labels.Counts, error) {
	return i.labels.ProjectCounts(ctx, project, tx...)
}

// CreateLabelCategory creates a label category of a project. See
// [labels.Instance.CreateCategory]. Records a `label` activity for actor
// (nil skips it).
//
// The label writes of a project change only its own categories: one of
// its group's answers an [*InheritedError] wrapping
// [labels.ErrCategoryManagedByGroup].
func (i *Instance) CreateLabelCategory(
	ctx context.Context,
	project types.IDV7,
	params labels.CategoryParams,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (labels.Category, error) {
	change := labelChange{project, actor, repository.ProjectActivityActionCreate, activityDetailCategory}
	return withLabelsChanged(ctx, i, change, tx, func(tx pgx.Tx) (labels.Category, types.IDV7, error) {
		c, err := i.labels.CreateCategory(ctx, labels.ProjectScope(project), params, tx)
		return c, c.ID, err
	})
}

// UpdateLabelCategory updates a label category of a project. See
// [labels.Instance.UpdateCategory]. Records a `label` activity.
func (i *Instance) UpdateLabelCategory(
	ctx context.Context,
	project, id types.IDV7,
	update labels.CategoryUpdate,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (labels.Category, error) {
	change := labelChange{project, actor, repository.ProjectActivityActionUpdate, activityDetailCategory}
	return withLabelsChanged(ctx, i, change, tx, func(tx pgx.Tx) (labels.Category, types.IDV7, error) {
		c, err := i.labels.UpdateCategory(ctx, labels.ProjectScope(project), id, update, tx)
		return c, id, err
	})
}

// DeleteLabelCategory deletes a label category of a project: its tasks
// lose its values, and the project's boards filtering on it lose it.
// Records a `label` activity.
func (i *Instance) DeleteLabelCategory(
	ctx context.Context,
	project, id types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	change := labelChange{project, actor, repository.ProjectActivityActionDelete, activityDetailCategory}
	_, err := withLabelsChanged(ctx, i, change, tx, func(tx pgx.Tx) (struct{}, types.IDV7, error) {
		if err := i.labels.DeleteCategory(ctx, labels.ProjectScope(project), id, tx); err != nil {
			return struct{}{}, id, err
		}
		return struct{}{}, id, i.dropLabelFromBoards(ctx, tx, project, id)
	})
	return err
}

// CreateLabelValue adds a value last in a label category of a project.
// See [labels.Instance.CreateValue]. Records a `label` activity.
func (i *Instance) CreateLabelValue(
	ctx context.Context,
	project, category types.IDV7,
	params labels.ValueParams,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (labels.Value, error) {
	change := labelChange{project, actor, repository.ProjectActivityActionCreate, activityDetailValue}
	return withLabelsChanged(ctx, i, change, tx, func(tx pgx.Tx) (labels.Value, types.IDV7, error) {
		v, err := i.labels.CreateValue(ctx, labels.ProjectScope(project), category, params, tx)
		return v, v.ID, err
	})
}

// UpdateLabelValue updates, or moves, a label value of a project. See
// [labels.Instance.UpdateValue]. Records a `label` activity.
func (i *Instance) UpdateLabelValue(
	ctx context.Context,
	project, id types.IDV7,
	update labels.ValueUpdate,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (labels.Value, error) {
	change := labelChange{project, actor, repository.ProjectActivityActionUpdate, activityDetailValue}
	return withLabelsChanged(ctx, i, change, tx, func(tx pgx.Tx) (labels.Value, types.IDV7, error) {
		v, err := i.labels.UpdateValue(ctx, labels.ProjectScope(project), id, update, tx)
		return v, id, err
	})
}

// DeleteLabelValue deletes a label value of a project: its tasks lose it,
// and the project's boards filtering on it lose it. Records a `label`
// activity.
func (i *Instance) DeleteLabelValue(
	ctx context.Context,
	project, id types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	change := labelChange{project, actor, repository.ProjectActivityActionDelete, activityDetailValue}
	_, err := withLabelsChanged(ctx, i, change, tx, func(tx pgx.Tx) (struct{}, types.IDV7, error) {
		if err := i.labels.DeleteValue(ctx, labels.ProjectScope(project), id, tx); err != nil {
			return struct{}{}, id, err
		}
		return struct{}{}, id, i.dropLabelFromBoards(ctx, tx, project, id)
	})
	return err
}

// Activity details of the `label` subject: which kind of thing changed.
const (
	activityDetailCategory = "category"
	activityDetailValue    = "value"
)

// labelChange is a change of a project's labels: who made it and how it
// is recorded.
type labelChange struct {
	project types.IDV7
	actor   *types.IDV7
	action  repository.ProjectActivityAction
	details string
}

// withLabelsChanged runs a change of a project's labels in a transaction,
// records its activity (subject: the id the change returns) and publishes
// [EventLabelsChanged] with it.
func withLabelsChanged[T any](
	ctx context.Context,
	i *Instance,
	c labelChange,
	tx []pgx.Tx,
	change func(tx pgx.Tx) (T, types.IDV7, error),
) (T, error) {
	var zero T
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return zero, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	out, subject, err := change(tx[0])
	if err != nil {
		return zero, i.managedByGroupError(ctx, err)
	}
	if c.actor != nil {
		if _, err = i.RecordActivity(ctx, RecordActivityParams{
			User: *c.actor, Project: c.project, Subject: repository.ProjectActivitySubjectLabel,
			SubjectID: subject, Action: c.action, Details: new(c.details),
		}, tx[0]); err != nil {
			return zero, err
		}
	}
	if err = i.publishEvent(ctx, tx[0], c.project, EventLabelsChanged, eventData{}); err != nil {
		return zero, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return zero, err
	}
	return out, nil
}

// dropLabelFromBoards removes a deleted label category or value from the
// filters of a project's boards.
func (i *Instance) dropLabelFromBoards(ctx context.Context, tx pgx.Tx, project, id types.IDV7) error {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx)
	rows, err := q.SelectProjectBoardsLabels(ctx, project)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list board label filters")
		return db.Error(err)
	}
	for _, r := range rows {
		filter, errFilter := boardLabels(r.Labels)
		if errFilter != nil {
			return errFilter
		}
		kept := filter.Without(id)
		if kept == filter {
			continue
		}
		raw, errFilter := marshalLabels(kept)
		if errFilter != nil {
			return errFilter
		}
		if err = q.UpdateProjectBoardLabels(
			ctx,
			&repository.UpdateProjectBoardLabelsParams{ID: r.ID, Labels: raw},
		); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to update a board label filter")
			return db.Error(err)
		}
	}
	return nil
}

// setTaskLabels replaces the labels of a task with values of its
// project's label categories.
func (i *Instance) setTaskLabels(
	ctx context.Context,
	tx pgx.Tx,
	task, project types.IDV7,
	values []types.IDV7,
) ([]labels.Label, error) {
	out, err := i.labels.SetTaskLabels(ctx, labels.ProjectScope(project), task, values, tx)
	if err != nil {
		return nil, err
	}
	return nonNilLabels(out), nil
}

// loadTasksLabels fills the Labels of tasks in place: an empty list for
// a task without labels.
func (i *Instance) loadTasksLabels(ctx context.Context, tasks []Task, tx ...pgx.Tx) error {
	if len(tasks) == 0 {
		return nil
	}
	byTask, err := i.labels.TasksLabels(ctx, slicesteroid.Map(tasks, func(t Task) types.IDV7 { return t.ID }), tx...)
	if err != nil {
		return err
	}
	for j := range tasks {
		tasks[j].Labels = nonNilLabels(byTask[tasks[j].ID])
	}
	return nil
}

// loadTaskLabels is [Instance.loadTasksLabels] for a single task.
func (i *Instance) loadTaskLabels(ctx context.Context, t Task, tx ...pgx.Tx) (Task, error) {
	tasks := []Task{t}
	if err := i.loadTasksLabels(ctx, tasks, tx...); err != nil {
		return Task{}, err
	}
	return tasks[0], nil
}

// boardLabels reads a board's stored label filter; nil for none.
func boardLabels(raw []byte) (*labels.Filter, error) {
	if len(raw) == 0 {
		return nil, nil //nolint:nilnil // No filter.
	}
	var out labels.Filter
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// marshalLabels is a label filter as stored; nil for none.
func marshalLabels(f *labels.Filter) ([]byte, error) {
	if f == nil {
		return nil, nil
	}
	return json.Marshal(f)
}

// nonNilLabels is labels, or an empty list.
func nonNilLabels(l []labels.Label) []labels.Label {
	if l == nil {
		return []labels.Label{}
	}
	return slices.Clip(l)
}
